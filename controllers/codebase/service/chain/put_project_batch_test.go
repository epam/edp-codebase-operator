package chain

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"
	testify "github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	gerritMocks "github.com/epam/edp-codebase-operator/v2/pkg/gerrit/mocks"
	gitproviderv2 "github.com/epam/edp-codebase-operator/v2/pkg/git"
	"github.com/epam/edp-codebase-operator/v2/pkg/git/gittest"
	"github.com/epam/edp-codebase-operator/v2/pkg/gitprovider"
	"github.com/epam/edp-codebase-operator/v2/pkg/gitprovider/mocks"
	"github.com/epam/edp-codebase-operator/v2/pkg/util"
)

// An update hook gets ref, old hash, new hash. A zero old hash is a create.
const refuseSecondUpdateOfMain = `#!/bin/sh
case "$1 $2" in
"refs/heads/main 0000000000000000000000000000000000000000") exit 0 ;;
"refs/heads/main "*) echo "main is locked"; exit 1 ;;
esac
`

const refuseFeature = `#!/bin/sh
[ "$1" != refs/heads/feature ]
`

// The outside repository and the GitServer each accept their own credentials only.
type batchedClone struct {
	srv       *gittest.Server
	seed      string
	bare      string
	codebase  *codebaseApi.Codebase
	k8sClient client.Client
	api       *mocks.MockGitProjectProvider
	handler   *PutProject
}

func newBatchedClone(t *testing.T) *batchedClone {
	t.Helper()
	t.Setenv(util.WorkDirEnv, t.TempDir())

	srv := gittest.NewServer(t, func(r gittest.Request) bool {
		if r.User == "outsider" {
			return r.Token == "clone-secret" && strings.HasPrefix(r.Path, "/outside/")
		}

		return r.User == "bot" && r.Token == "tkn" && strings.HasPrefix(r.Path, "/group/")
	}, nil)

	c := &batchedClone{
		srv:  srv,
		seed: newOutsideRepository(t, srv),
		bare: srv.InitBare(t, "group/test-app.git", "260000"),
		codebase: &codebaseApi.Codebase{
			ObjectMeta: metav1.ObjectMeta{Name: "test-app", Namespace: modeTestNamespace},
			Spec: codebaseApi.CodebaseSpec{
				Strategy:                    codebaseApi.Clone,
				GitServer:                   "gitlab",
				GitUrlPath:                  "/group/test-app",
				DefaultBranch:               "main",
				BranchToCopyInDefaultBranch: "develop",
				Repository:                  &codebaseApi.Repository{Url: srv.URL + "/outside/app.git"},
			},
		},
		api: mocks.NewMockGitProjectProvider(t),
	}

	cloneCredentials := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      c.codebase.GetCloneRepositoryCredentialSecret(),
			Namespace: modeTestNamespace,
		},
		Data: map[string][]byte{"username": []byte("outsider"), "password": []byte("clone-secret")},
	}

	c.k8sClient = fake.NewClientBuilder().
		WithScheme(modeTestScheme(t)).
		WithObjects(c.codebase, cloneCredentials, localGitServer(t, srv), fullGitServerSecret("gitlab-secret")).
		WithStatusSubresource(c.codebase).
		Build()

	c.api.EXPECT().ProjectExists(testify.Anything, testify.Anything, "tkn", "group/test-app").Return(true, nil).
		Maybe()

	c.handler = NewPutProject(
		c.k8sClient,
		gerritMocks.NewMockClient(t),
		nil,
		func(*codebaseApi.GitServer, string) (gitprovider.GitProjectProvider, error) { return c.api, nil },
		gitproviderv2.NewGitProviderFactory,
	)

	return c
}

func (c *batchedClone) serve() error {
	return c.handler.ServeRequest(ctrl.LoggerInto(context.Background(), logr.Discard()), c.codebase)
}

func (c *batchedClone) expectSetDefaultBranch(err error) {
	c.api.EXPECT().SetDefaultBranch(testify.Anything, testify.Anything, "tkn", "group/test-app", "main").
		Return(err).Once()
}

func (c *batchedClone) requirePushedStatus(t *testing.T) {
	t.Helper()

	got := &codebaseApi.Codebase{}
	require.NoError(t, c.k8sClient.Get(context.Background(), client.ObjectKeyFromObject(c.codebase), got))
	require.Equal(t, util.ProjectPushedStatus, got.Status.Git)
}

func TestPutProject_ServeRequest_ContinuesBatchedPush(t *testing.T) {
	tests := []struct {
		name string
		// keepWorkDir is false for an operator restart between the two reconciles.
		keepWorkDir bool
	}{
		{name: "work directory kept", keepWorkDir: true},
		{name: "work directory lost", keepWorkDir: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newBatchedClone(t)
			hook := filepath.Join(c.bare, "hooks", "update")
			require.NoError(t, os.WriteFile(hook, []byte(refuseSecondUpdateOfMain), 0o700))

			err := c.serve()
			require.ErrorIs(t, err, gitproviderv2.ErrReferenceRejected)
			require.ErrorContains(t, err, "delete the repository")
			assert.Equal(t, util.ProjectBatchedPushInProgressStatus, c.codebase.Status.Git)

			develop := gittest.Run(t, "-C", c.seed, "rev-parse", "develop")
			require.NotEqual(t, develop, gittest.Run(t, "-C", c.bare, "rev-parse", "main"), "main must be incomplete")

			require.NoError(t, os.Remove(hook))

			if !tt.keepWorkDir {
				require.NoError(t, os.RemoveAll(util.GetWorkDir(c.codebase.Name, c.codebase.Namespace)))
			}

			c.expectSetDefaultBranch(nil)
			require.NoError(t, c.serve())
			c.requirePushedStatus(t)

			gittest.Run(t, "-C", c.seed, "reset", "--quiet", "--hard", "develop")
			assert.Equal(t, gittest.Refs(t, c.seed), gittest.Refs(t, c.bare))

			for _, r := range c.srv.Requests("/outside/") {
				assert.Contains(t, []string{"", "outsider"}, r.User)
			}

			for _, r := range c.srv.Requests("/group/") {
				assert.Equal(t, "bot", r.User)
			}
		})
	}
}

func TestPutProject_ServeRequest_AdoptsCompletedBatchedPush(t *testing.T) {
	c := newBatchedClone(t)

	c.expectSetDefaultBranch(errors.New("forbidden"))
	require.ErrorContains(t, c.serve(), "forbidden")

	developer := filepath.Join(t.TempDir(), "developer")
	gittest.Run(t, "clone", "--quiet", c.bare, developer)
	gittest.CommitBlob(t, developer, "new", 100)
	gittest.Run(t, "-C", c.bare, "fetch", "--quiet", developer, "main:main")

	want := gittest.Refs(t, c.bare)

	c.expectSetDefaultBranch(nil)
	require.NoError(t, c.serve())
	c.requirePushedStatus(t)
	assert.Equal(t, want, gittest.Refs(t, c.bare))
}

func TestPutProject_ServeRequest_RefusedDeleteOfTemporaryBranch(t *testing.T) {
	c := newBatchedClone(t)

	gittest.Run(t, "-C", c.bare, "fetch", "--quiet", c.seed, "main:refs/heads/krci-import/part")
	gittest.Run(t, "-C", c.bare, "config", "receive.denyDeletes", "true")

	c.expectSetDefaultBranch(nil)
	require.NoError(t, c.serve())
	c.requirePushedStatus(t)
	assert.Contains(t, gittest.Refs(t, c.bare), "refs/heads/krci-import/part")
}

func TestPrepareGitRepository_CloneStrategyKeepsCloneCredentialsFromGitServer(t *testing.T) {
	c := newBatchedClone(t)

	c.expectSetDefaultBranch(nil)
	require.NoError(t, c.serve())
	require.NoError(t, os.RemoveAll(util.GetWorkDir(c.codebase.Name, c.codebase.Namespace)))
	// HEAD is not the default branch, so the checkout after the clone fetches from the GitServer.
	gittest.Run(t, "-C", c.bare, "symbolic-ref", "HEAD", "refs/heads/feature")

	ctx := ctrl.LoggerInto(context.Background(), logr.Discard())
	repoContext, err := PrepareGitRepository(ctx, c.k8sClient, c.codebase, gitproviderv2.NewGitProviderFactory)

	for _, r := range c.srv.Requests("/group/") {
		assert.Equal(t, "bot", r.User)
	}

	require.NoError(t, err)
	assert.Equal(t, "main", gittest.Run(t, "-C", repoContext.WorkDir, "branch", "--show-current"))
	assert.Equal(t,
		gittest.Run(t, "-C", c.bare, "rev-parse", "main"),
		gittest.Run(t, "-C", repoContext.WorkDir, "rev-parse", "HEAD"))
}

func TestPutProject_ServeRequest_RemoteAheadLeavesNoStaleWorkDir(t *testing.T) {
	c := newBatchedClone(t)
	hook := filepath.Join(c.bare, "hooks", "update")
	require.NoError(t, os.WriteFile(hook, []byte(refuseFeature), 0o700))
	require.ErrorIs(t, c.serve(), gitproviderv2.ErrReferenceRejected)
	require.NoError(t, os.Remove(hook))

	developer := filepath.Join(t.TempDir(), "developer")
	gittest.Run(t, "clone", "--quiet", c.bare, developer)
	gittest.CommitBlob(t, developer, "new", 100)
	gittest.Run(t, "-C", c.bare, "fetch", "--quiet", developer, "main:main")

	c.expectSetDefaultBranch(nil)
	require.NoError(t, c.serve())

	ctx := ctrl.LoggerInto(context.Background(), logr.Discard())
	repoContext, err := PrepareGitRepository(ctx, c.k8sClient, c.codebase, gitproviderv2.NewGitProviderFactory)
	require.NoError(t, err)

	gittest.CommitBlob(t, repoContext.WorkDir, "templates", 100)
	require.NoError(t, repoContext.Access.Git().Push(ctx, repoContext.WorkDir, gitproviderv2.RefSpecPushAllBranches))
	assert.Equal(t,
		gittest.Run(t, "-C", developer, "rev-parse", "main"),
		gittest.Run(t, "-C", c.bare, "rev-parse", "main~1"))
}

func TestPutProject_ServeRequest_SwitchToNameSshKeySecretDuringBatchedPush(t *testing.T) {
	c := newBatchedClone(t)
	hook := filepath.Join(c.bare, "hooks", "update")
	require.NoError(t, os.WriteFile(hook, []byte(refuseSecondUpdateOfMain), 0o700))
	require.ErrorIs(t, c.serve(), gitproviderv2.ErrReferenceRejected)
	require.NoError(t, os.Remove(hook))
	gittest.Run(t, "-C", c.bare, "branch", "krci-import/part", "main")

	gitServer := &codebaseApi.GitServer{}
	require.NoError(t, c.k8sClient.Get(context.Background(),
		client.ObjectKey{Namespace: modeTestNamespace, Name: "gitlab"}, gitServer))

	gitServer.Spec.SecretRef = nil
	gitServer.Spec.NameSshKeySecret = "gitlab-secret"
	require.NoError(t, c.k8sClient.Update(context.Background(), gitServer))

	c.handler.gitProviderFactory = func(cfg gitproviderv2.Config) gitproviderv2.Git {
		if cfg.SSHKey == "" {
			return gitproviderv2.NewGitProviderFactory(cfg)
		}

		return httpsRemote{
			Git: gitproviderv2.NewGitProviderFactory(gitproviderv2.Config{Username: "bot", Token: "tkn"}),
			url: c.srv.URL + "/group/test-app.git",
		}
	}

	c.expectSetDefaultBranch(nil)
	require.NoError(t, c.serve())
	c.requirePushedStatus(t)

	gittest.Run(t, "-C", c.seed, "reset", "--quiet", "--hard", "develop")
	assert.Equal(t, gittest.Refs(t, c.seed), gittest.Refs(t, c.bare))
}

func TestPutProject_ServeRequest_SwitchToSecretRefAfterSinglePush(t *testing.T) {
	c := newBatchedClone(t)
	gittest.Run(t, "-C", c.bare, "fetch", "--quiet", c.seed, "main:main")

	want := gittest.Refs(t, c.bare)
	c.codebase.Status.Git = util.ProjectPushInProgressStatus

	c.expectSetDefaultBranch(nil)
	require.NoError(t, c.serve())
	c.requirePushedStatus(t)
	assert.Equal(t, want, gittest.Refs(t, c.bare))
	assert.Empty(t, c.srv.Requests("/outside/"))
}

// httpsRemote replaces the SSH remote of a legacy GitServer: the tests run no SSH server.
type httpsRemote struct {
	gitproviderv2.Git
	url string
}

func (r httpsRemote) AddRemoteLink(ctx context.Context, directory, _ string) error {
	return r.Git.AddRemoteLink(ctx, directory, r.url)
}

func (r httpsRemote) ResolveRemoteReference(ctx context.Context, _, ref string) (string, error) {
	return r.Git.ResolveRemoteReference(ctx, r.url, ref)
}

func newOutsideRepository(t *testing.T, srv *gittest.Server) string {
	t.Helper()

	seed := filepath.Join(t.TempDir(), "seed")
	gittest.Run(t, "init", "--quiet", "-b", "main", seed)
	gittest.CommitBlob(t, seed, "base", 100)
	gittest.Run(t, "-C", seed, "switch", "--quiet", "-c", "develop")

	for _, name := range []string{"c1", "c2", "c3", "c4", "c5"} {
		gittest.CommitBlob(t, seed, name, 100_000)
	}

	gittest.Run(t, "-C", seed, "tag", "-a", "-m", "v1", "v1")
	gittest.Run(t, "-C", seed, "switch", "--quiet", "-c", "feature")
	gittest.CommitBlob(t, seed, "feature", 100_000)
	gittest.Run(t, "-C", seed, "switch", "--quiet", "main")
	gittest.CommitBlob(t, seed, "main-only", 100)

	gittest.Run(t, "clone", "--quiet", "--bare", seed, filepath.Join(srv.Root, "outside", "app.git"))

	return seed
}

func localGitServer(t *testing.T, srv *gittest.Server) *codebaseApi.GitServer {
	t.Helper()

	u, err := url.Parse(srv.URL)
	require.NoError(t, err)

	port, err := strconv.ParseInt(u.Port(), 10, 32)
	require.NoError(t, err)

	gitServer := secretRefGitLabServer()
	gitServer.Spec.GitHost = u.Hostname()
	gitServer.Spec.HttpsPort = int32(port)

	return gitServer
}
