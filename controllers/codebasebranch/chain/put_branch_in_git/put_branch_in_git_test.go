package put_branch_in_git

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"
	testifymock "github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	coreV1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	"github.com/epam/edp-codebase-operator/v2/controllers/codebasebranch/service"
	gitproviderv2 "github.com/epam/edp-codebase-operator/v2/pkg/git"
	"github.com/epam/edp-codebase-operator/v2/pkg/git/gittest"
	gitServerMocks "github.com/epam/edp-codebase-operator/v2/pkg/git/mocks"
	"github.com/epam/edp-codebase-operator/v2/pkg/util"
)

const (
	fakeName      = "fake-name"
	fakeNamespace = "fake-namespace"
)

func TestPutBranchInGit_ShouldBeExecutedSuccessfullyWithDefaultVersioning(t *testing.T) {
	c := &codebaseApi.Codebase{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-app",
			Namespace: "default",
		},
		Spec: codebaseApi.CodebaseSpec{
			GitServer:  "gitserver",
			GitUrlPath: "/test-app",
		},
		Status: codebaseApi.CodebaseStatus{
			Available: true,
		},
	}

	gs := &codebaseApi.GitServer{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "gitserver",
			Namespace: "default",
		},
		Spec: codebaseApi.GitServerSpec{
			SecretRef: &codebaseApi.GitServerSecretRef{Name: "secret"},
			GitHost:   "git-host",
		},
	}

	s := &coreV1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "secret",
			Namespace: "default",
		},
		Data: map[string][]byte{
			util.GitServerSecretTokenField:    []byte("tkn"),
			util.GitServerSecretUserNameField: []byte("bot"),
		},
	}

	cb := &codebaseApi.CodebaseBranch{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "feature-branch",
			Namespace: "default",
		},
		Spec: codebaseApi.CodebaseBranchSpec{
			CodebaseName: "test-app",
			BranchName:   "feature-branch",
			FromCommit:   "commitsha",
		},
	}

	scheme := runtime.NewScheme()
	require.NoError(t, codebaseApi.AddToScheme(scheme))
	require.NoError(t, coreV1.AddToScheme(scheme))

	fakeCl := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(c, gs, cb, s).
		WithStatusSubresource(cb).
		Build()

	mGit := gitServerMocks.NewMockGit(t)

	mGit.On(
		"CreateRemoteBranchViaRefUpdate",
		testifymock.Anything,
		testifymock.Anything,
		cb.Spec.BranchName,
		cb.Spec.FromCommit,
	).Return(nil)

	err := PutBranchInGit{
		Client: fakeCl,
		GitProviderFactory: func(cfg gitproviderv2.Config) gitproviderv2.Git {
			return mGit
		},
	}.ServeRequest(ctrl.LoggerInto(context.Background(), logr.Discard()), cb)

	assert.NoError(t, err)
}

func TestPutBranchInGit_ShouldFailCreateRemoteBranch(t *testing.T) {
	t.Setenv(util.WorkDirEnv, t.TempDir())

	c := &codebaseApi.Codebase{
		ObjectMeta: metav1.ObjectMeta{
			Name:      fakeName,
			Namespace: fakeNamespace,
		},
		Spec: codebaseApi.CodebaseSpec{
			GitServer:     fakeName,
			GitUrlPath:    fakeName,
			DefaultBranch: "main",
		},
		Status: codebaseApi.CodebaseStatus{
			Available: true,
		},
	}

	gs := &codebaseApi.GitServer{
		ObjectMeta: metav1.ObjectMeta{
			Name:      fakeName,
			Namespace: fakeNamespace,
		},
		Spec: codebaseApi.GitServerSpec{
			SecretRef: &codebaseApi.GitServerSecretRef{Name: fakeName},
			GitHost:   fakeName,
		},
	}

	s := &coreV1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      fakeName,
			Namespace: fakeNamespace,
		},
		Data: map[string][]byte{
			util.GitServerSecretTokenField:    []byte("tkn"),
			util.GitServerSecretUserNameField: []byte("bot"),
		},
	}

	cb := &codebaseApi.CodebaseBranch{
		ObjectMeta: metav1.ObjectMeta{
			Name:      fakeName,
			Namespace: fakeNamespace,
		},
		Spec: codebaseApi.CodebaseBranchSpec{
			CodebaseName: fakeName,
			BranchName:   fakeName,
			FromCommit:   "commitsha",
		},
	}

	scheme := runtime.NewScheme()
	require.NoError(t, codebaseApi.AddToScheme(scheme))
	require.NoError(t, coreV1.AddToScheme(scheme))

	fakeCl := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(c, gs, cb, s).
		WithStatusSubresource(cb).
		Build()

	mGit := gitServerMocks.NewMockGit(t)

	mGit.On(
		"CreateRemoteBranchViaRefUpdate",
		testifymock.Anything,
		testifymock.Anything,
		fakeName,
		testifymock.Anything,
	).Return(errors.New("failed to create remote branch"))

	err := PutBranchInGit{
		Client: fakeCl,
		GitProviderFactory: func(cfg gitproviderv2.Config) gitproviderv2.Git {
			return mGit
		},
	}.ServeRequest(ctrl.LoggerInto(context.Background(), logr.Discard()), cb)

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "failed to create remote branch")
}

func TestPutBranchInGit_CodebaseShouldNotBeFound(t *testing.T) {
	cb := &codebaseApi.CodebaseBranch{
		ObjectMeta: metav1.ObjectMeta{
			Name:      fakeName,
			Namespace: fakeNamespace,
		},
		Spec: codebaseApi.CodebaseBranchSpec{
			CodebaseName: fakeName,
		},
	}
	scheme := runtime.NewScheme()
	require.NoError(t, codebaseApi.AddToScheme(scheme))

	fakeCl := fake.NewClientBuilder().
		WithScheme(scheme).
		WithRuntimeObjects(cb).
		WithStatusSubresource(cb).
		Build()

	err := PutBranchInGit{
		Client: fakeCl,
	}.ServeRequest(ctrl.LoggerInto(context.Background(), logr.Discard()), cb)

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "failed to fetch Codebase")
	assert.Equal(t, codebaseApi.PutGitBranch, cb.Status.Action)
}

func TestPutBranchInGit_ShouldThrowCodebaseBranchReconcileError(t *testing.T) {
	c := &codebaseApi.Codebase{
		ObjectMeta: metav1.ObjectMeta{
			Name:      fakeName,
			Namespace: fakeNamespace,
		},
		Spec: codebaseApi.CodebaseSpec{
			GitServer:  fakeName,
			GitUrlPath: fakeName,
		},
		Status: codebaseApi.CodebaseStatus{
			Available: false,
		},
	}

	cb := &codebaseApi.CodebaseBranch{
		ObjectMeta: metav1.ObjectMeta{
			Name:      fakeName,
			Namespace: fakeNamespace,
		},
		Spec: codebaseApi.CodebaseBranchSpec{
			CodebaseName: fakeName,
		},
	}
	gs := &codebaseApi.GitServer{
		ObjectMeta: metav1.ObjectMeta{Name: fakeName, Namespace: fakeNamespace},
		Spec:       codebaseApi.GitServerSpec{SecretRef: &codebaseApi.GitServerSecretRef{Name: fakeName}},
	}
	scheme := runtime.NewScheme()
	scheme.AddKnownTypes(metav1.SchemeGroupVersion, c, cb, gs)
	fakeCl := fake.NewClientBuilder().
		WithScheme(scheme).
		WithRuntimeObjects(c, cb, gs).
		WithStatusSubresource(cb).
		Build()

	err := PutBranchInGit{
		Client: fakeCl,
	}.ServeRequest(ctrl.LoggerInto(context.Background(), logr.Discard()), cb)

	_, ok := err.(*util.CodebaseBranchReconcileError)
	assert.True(t, ok, "wrong type of error")
}

func TestPutBranchInGit_ShouldBeExecutedSuccessfullyWithEdpVersioning(t *testing.T) {
	c := &codebaseApi.Codebase{
		ObjectMeta: metav1.ObjectMeta{
			Name:      fakeName,
			Namespace: fakeNamespace,
		},
		Spec: codebaseApi.CodebaseSpec{
			GitServer:  fakeName,
			GitUrlPath: fakeName,
			Versioning: codebaseApi.Versioning{
				Type:      codebaseApi.VersioningTypeSemver,
				StartFrom: nil,
			},
			DefaultBranch: "main",
		},
		Status: codebaseApi.CodebaseStatus{
			Available: true,
		},
	}

	gs := &codebaseApi.GitServer{
		ObjectMeta: metav1.ObjectMeta{
			Name:      fakeName,
			Namespace: fakeNamespace,
		},
		Spec: codebaseApi.GitServerSpec{
			SecretRef: &codebaseApi.GitServerSecretRef{Name: fakeName},
			GitHost:   fakeName,
		},
	}

	s := &coreV1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      fakeName,
			Namespace: fakeNamespace,
		},
		Data: map[string][]byte{
			util.GitServerSecretTokenField:    []byte("tkn"),
			util.GitServerSecretUserNameField: []byte("bot"),
		},
	}

	cb := &codebaseApi.CodebaseBranch{
		ObjectMeta: metav1.ObjectMeta{
			Name:      fakeName,
			Namespace: fakeNamespace,
		},
		Spec: codebaseApi.CodebaseBranchSpec{
			CodebaseName: fakeName,
			Version:      util.GetStringP("version3"),
			BranchName:   fakeName,
			FromCommit:   "",
		},
		Status: codebaseApi.CodebaseBranchStatus{
			VersionHistory: []string{"version1", "version2"},
		},
	}

	scheme := runtime.NewScheme()
	scheme.AddKnownTypes(metav1.SchemeGroupVersion, c, gs, cb)
	scheme.AddKnownTypes(coreV1.SchemeGroupVersion, s)
	fakeCl := fake.NewClientBuilder().
		WithScheme(scheme).
		WithRuntimeObjects(c, gs, cb, s).
		WithStatusSubresource(cb).
		Build()

	mGit := gitServerMocks.NewMockGit(t)

	// Empty FromCommit must fall back to the codebase default branch.
	mGit.On("CreateRemoteBranchViaRefUpdate", testifymock.Anything, testifymock.Anything, fakeName, "main").Return(nil)

	err := PutBranchInGit{
		Client: fakeCl,
		GitProviderFactory: func(cfg gitproviderv2.Config) gitproviderv2.Git {
			return mGit
		},
		Service: &service.CodebaseBranchServiceProvider{
			Client: fakeCl,
		},
	}.ServeRequest(ctrl.LoggerInto(context.Background(), logr.Discard()), cb)

	assert.NoError(t, err)
}

func TestPutBranchInGit_ShouldFailToSetIntermediateStatus(t *testing.T) {
	cb := &codebaseApi.CodebaseBranch{}

	scheme := runtime.NewScheme()
	fakeCl := fake.NewClientBuilder().WithScheme(scheme).WithRuntimeObjects().Build()

	err := PutBranchInGit{
		Client: fakeCl,
		Service: &service.CodebaseBranchServiceProvider{
			Client: fakeCl,
		},
	}.ServeRequest(ctrl.LoggerInto(context.Background(), logr.Discard()), cb)

	assert.Error(t, err)
}

func TestPutBranchInGit_GitServerShouldNotBeFound(t *testing.T) {
	c := &codebaseApi.Codebase{
		ObjectMeta: metav1.ObjectMeta{
			Name:      fakeName,
			Namespace: fakeNamespace,
		},
		Spec: codebaseApi.CodebaseSpec{
			GitServer:  fakeName,
			GitUrlPath: fakeName,
		},
		Status: codebaseApi.CodebaseStatus{
			Available: true,
		},
	}

	cb := &codebaseApi.CodebaseBranch{
		ObjectMeta: metav1.ObjectMeta{
			Name:      fakeName,
			Namespace: fakeNamespace,
		},
		Spec: codebaseApi.CodebaseBranchSpec{
			CodebaseName: fakeName,
		},
	}

	scheme := runtime.NewScheme()
	require.NoError(t, codebaseApi.AddToScheme(scheme))
	require.NoError(t, coreV1.AddToScheme(scheme))
	fakeCl := fake.NewClientBuilder().
		WithScheme(scheme).
		WithRuntimeObjects(c, cb).
		WithStatusSubresource(cb).
		Build()

	err := PutBranchInGit{
		Client: fakeCl,
	}.ServeRequest(ctrl.LoggerInto(context.Background(), logr.Discard()), cb)

	assert.Error(t, err)

	assert.Contains(t, err.Error(), "failed to fetch GitServer")
}

func TestPutBranchInGit_SecretShouldNotBeFound(t *testing.T) {
	c := &codebaseApi.Codebase{
		ObjectMeta: metav1.ObjectMeta{
			Name:      fakeName,
			Namespace: fakeNamespace,
		},
		Spec: codebaseApi.CodebaseSpec{
			GitServer:  fakeName,
			GitUrlPath: fakeName,
		},
		Status: codebaseApi.CodebaseStatus{
			Available: true,
		},
	}

	gs := &codebaseApi.GitServer{
		ObjectMeta: metav1.ObjectMeta{
			Name:      fakeName,
			Namespace: fakeNamespace,
		},
		Spec: codebaseApi.GitServerSpec{
			SecretRef: &codebaseApi.GitServerSecretRef{Name: fakeName},
			GitHost:   fakeName,
		},
	}

	cb := &codebaseApi.CodebaseBranch{
		ObjectMeta: metav1.ObjectMeta{
			Name:      fakeName,
			Namespace: fakeNamespace,
		},
		Spec: codebaseApi.CodebaseBranchSpec{
			CodebaseName: fakeName,
		},
	}

	scheme := runtime.NewScheme()
	scheme.AddKnownTypes(metav1.SchemeGroupVersion, c, gs, cb)
	scheme.AddKnownTypes(coreV1.SchemeGroupVersion, &coreV1.Secret{})
	fakeCl := fake.NewClientBuilder().
		WithScheme(scheme).
		WithRuntimeObjects(c, gs, cb).
		WithStatusSubresource(cb).
		Build()

	err := PutBranchInGit{
		Client: fakeCl,
	}.ServeRequest(ctrl.LoggerInto(context.Background(), logr.Discard()), cb)

	assert.Error(t, err)
	assert.Contains(t, err.Error(), fmt.Sprintf("failed to get GitServer secret %s", fakeName))
}

func TestPutBranchInGit_SkipAlreadyCreated(t *testing.T) {
	codeBaseBranch := &codebaseApi.CodebaseBranch{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "fake",
			Namespace: "default",
		},
		Spec: codebaseApi.CodebaseBranchSpec{
			CodebaseName: "fake",
			BranchName:   "fake",
		},
		Status: codebaseApi.CodebaseBranchStatus{
			Git: codebaseApi.CodebaseBranchGitStatusBranchCreated,
		},
	}

	mGit := gitServerMocks.NewMockGit(t)
	err := PutBranchInGit{
		Client: fake.NewClientBuilder().Build(),
		GitProviderFactory: func(cfg gitproviderv2.Config) gitproviderv2.Git {
			return mGit
		},
	}.ServeRequest(ctrl.LoggerInto(context.Background(), logr.Discard()), codeBaseBranch)

	require.NoError(t, err)
}

func TestPutBranchInGit_GitServer(t *testing.T) {
	tests := []struct {
		name       string
		spec       codebaseApi.GitServerSpec
		wantURL    string
		wantConfig gitproviderv2.Config
		wantErr    string
	}{
		{
			name: "secretRef: HTTPS with the secret username and token",
			spec: codebaseApi.GitServerSpec{
				GitProvider: codebaseApi.GitProviderGitlab,
				GitHost:     "gitlab.example.com",
				HttpsPort:   443,
				SecretRef:   &codebaseApi.GitServerSecretRef{Name: "secret"},
			},
			wantURL: "https://gitlab.example.com/group/test-app.git",
			wantConfig: gitproviderv2.Config{
				Token:    "tkn",
				Username: "bot",
			},
		},
		{
			name: "gerrit with secretRef: HTTPS with the secret username and token",
			spec: codebaseApi.GitServerSpec{
				GitProvider: codebaseApi.GitProviderGerrit,
				GitHost:     "gerrit.example.com",
				HttpsPort:   443,
				SecretRef:   &codebaseApi.GitServerSecretRef{Name: "secret"},
			},
			wantURL: "https://gerrit.example.com/group/test-app.git",
			wantConfig: gitproviderv2.Config{
				Token:    "tkn",
				Username: "bot",
			},
		},
		{
			name: "legacy GitServer: no Git operation",
			spec: codebaseApi.GitServerSpec{
				GitProvider:      codebaseApi.GitProviderGitlab,
				GitHost:          "gitlab.example.com",
				HttpsPort:        443,
				NameSshKeySecret: "secret",
			},
			wantErr: "GitServer gitserver has no secretRef: set spec.secretRef.name, see the GitServer status",
		},
		{
			name: "refused gitHost: no Git operation",
			spec: codebaseApi.GitServerSpec{
				GitProvider: codebaseApi.GitProviderGitlab,
				GitHost:     "http://gitlab.example.com",
				HttpsPort:   443,
				SecretRef:   &codebaseApi.GitServerSecretRef{Name: "secret"},
			},
			wantErr: "GitServer gitserver: spec.gitHost must be a host name, without a scheme, a path or credentials",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &codebaseApi.Codebase{
				ObjectMeta: metav1.ObjectMeta{Name: "test-app", Namespace: "default"},
				Spec: codebaseApi.CodebaseSpec{
					GitServer:     "gitserver",
					GitUrlPath:    "/group/test-app",
					DefaultBranch: "main",
				},
				// A Codebase on a refused GitServer is not available.
				Status: codebaseApi.CodebaseStatus{Available: tt.wantErr == ""},
			}
			gs := &codebaseApi.GitServer{
				ObjectMeta: metav1.ObjectMeta{Name: "gitserver", Namespace: "default"},
				Spec:       tt.spec,
			}
			s := &coreV1.Secret{
				ObjectMeta: metav1.ObjectMeta{Name: "secret", Namespace: "default"},
				Data: map[string][]byte{
					util.GitServerSecretTokenField:         []byte("tkn"),
					util.GitServerSecretUserNameField:      []byte("bot"),
					util.GitServerSecretWebhookSecretField: []byte("hook-secret"),
				},
			}
			cb := &codebaseApi.CodebaseBranch{
				ObjectMeta: metav1.ObjectMeta{Name: "test-app-feature", Namespace: "default"},
				Spec: codebaseApi.CodebaseBranchSpec{
					CodebaseName: "test-app",
					BranchName:   "feature",
				},
			}

			scheme := runtime.NewScheme()
			require.NoError(t, codebaseApi.AddToScheme(scheme))
			require.NoError(t, coreV1.AddToScheme(scheme))

			fakeCl := fake.NewClientBuilder().
				WithScheme(scheme).
				WithObjects(c, gs, cb, s).
				WithStatusSubresource(cb).
				Build()

			mGit := gitServerMocks.NewMockGit(t)
			if tt.wantErr == "" {
				mGit.EXPECT().
					CreateRemoteBranchViaRefUpdate(testifymock.Anything, tt.wantURL, "feature", "main").
					Return(nil)
			}

			var configs []gitproviderv2.Config

			err := PutBranchInGit{
				Client: fakeCl,
				GitProviderFactory: func(cfg gitproviderv2.Config) gitproviderv2.Git {
					configs = append(configs, cfg)

					return mGit
				},
			}.ServeRequest(ctrl.LoggerInto(context.Background(), logr.Discard()), cb)

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				assert.Equal(t, tt.wantErr, cb.Status.DetailedMessage)
				assert.Equal(t, util.StatusFailed, cb.Status.Status)
				assert.Empty(t, configs)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, []gitproviderv2.Config{tt.wantConfig}, configs)
			assert.Equal(t, codebaseApi.CodebaseBranchGitStatusBranchCreated, cb.Status.Git)
		})
	}
}

func TestPutBranchInGit_GerritSecretRef(t *testing.T) {
	srv := gittest.NewServer(t, func(r gittest.Request) bool { return r.User == "bot" && r.Token == "tkn" }, nil)
	bare := srv.InitBare(t, "group/test-app.git", "0")

	seed := filepath.Join(t.TempDir(), "seed")
	gittest.Run(t, "init", "--quiet", "-b", "main", seed)
	gittest.CommitBlob(t, seed, "base", 100)
	gittest.Run(t, "-C", bare, "fetch", "--quiet", seed, "main:main")

	u, err := url.Parse(srv.URL)
	require.NoError(t, err)

	port, err := strconv.ParseInt(u.Port(), 10, 32)
	require.NoError(t, err)

	branch := &codebaseApi.CodebaseBranch{
		ObjectMeta: metav1.ObjectMeta{Name: "test-app-release", Namespace: "default"},
		Spec:       codebaseApi.CodebaseBranchSpec{CodebaseName: "test-app", BranchName: "release/1.0"},
	}

	scheme := runtime.NewScheme()
	require.NoError(t, codebaseApi.AddToScheme(scheme))
	require.NoError(t, coreV1.AddToScheme(scheme))

	k8sClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(
			branch,
			&codebaseApi.Codebase{
				ObjectMeta: metav1.ObjectMeta{Name: "test-app", Namespace: "default"},
				Spec: codebaseApi.CodebaseSpec{
					GitServer:     "gerrit",
					GitUrlPath:    "/group/test-app",
					DefaultBranch: "main",
				},
				Status: codebaseApi.CodebaseStatus{Available: true},
			},
			&codebaseApi.GitServer{
				ObjectMeta: metav1.ObjectMeta{Name: "gerrit", Namespace: "default"},
				Spec: codebaseApi.GitServerSpec{
					GitProvider: codebaseApi.GitProviderGerrit,
					GitHost:     u.Hostname(),
					HttpsPort:   int32(port),
					SecretRef:   &codebaseApi.GitServerSecretRef{Name: "ci-gerrit"},
				},
			},
			&coreV1.Secret{
				ObjectMeta: metav1.ObjectMeta{Name: "ci-gerrit", Namespace: "default"},
				Data: map[string][]byte{
					util.GitServerSecretTokenField:    []byte("tkn"),
					util.GitServerSecretUserNameField: []byte("bot"),
				},
			},
		).
		WithStatusSubresource(branch).
		Build()

	require.NoError(t, PutBranchInGit{
		Client:             k8sClient,
		GitProviderFactory: gitproviderv2.NewGitProviderFactory,
	}.ServeRequest(ctrl.LoggerInto(context.Background(), logr.Discard()), branch))

	assert.Equal(t, codebaseApi.CodebaseBranchGitStatusBranchCreated, branch.Status.Git)
	assert.Equal(t,
		gittest.Run(t, "-C", bare, "rev-parse", "main"),
		gittest.Run(t, "-C", bare, "rev-parse", "release/1.0"))
}
