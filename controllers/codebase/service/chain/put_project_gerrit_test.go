package chain

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/go-logr/logr"
	"github.com/go-resty/resty/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	"github.com/epam/edp-codebase-operator/v2/pkg/gerrit"
	gerritMocks "github.com/epam/edp-codebase-operator/v2/pkg/gerrit/mocks"
	gitproviderv2 "github.com/epam/edp-codebase-operator/v2/pkg/git"
	"github.com/epam/edp-codebase-operator/v2/pkg/git/gittest"
	"github.com/epam/edp-codebase-operator/v2/pkg/gitprovider"
	"github.com/epam/edp-codebase-operator/v2/pkg/gitprovider/mocks"
	"github.com/epam/edp-codebase-operator/v2/pkg/util"
)

const (
	gerritExists  = "GET /a/projects/group%2Ftest-app"
	gerritCreate  = "PUT /a/projects/group%2Ftest-app"
	gerritSetHead = "PUT /a/projects/group%2Ftest-app/HEAD"
)

// fakeGerrit serves the REST API and Git of one project on one address, as Gerrit does.
type fakeGerrit struct {
	srv *gittest.Server
	// bare holds the repository after the create request, pending before it.
	bare    string
	pending string

	mu    sync.Mutex
	calls []string
	// answers maps a request to the HTTP status of its next answer.
	answers map[string]int
}

func newFakeGerrit(t *testing.T) *fakeGerrit {
	t.Helper()

	g := &fakeGerrit{answers: map[string]int{}}
	g.srv = gittest.NewServer(t, func(r gittest.Request) bool {
		if strings.HasPrefix(r.Path, "/outside/") {
			return r.User == "" && r.Token == ""
		}

		return r.User == "bot" && r.Token == "tkn"
	}, nil)
	g.srv.Handle("/a/", g)

	g.pending = g.srv.InitBare(t, "pending.git", "0")
	g.bare = filepath.Join(g.srv.Root, "group", "test-app.git")

	// A new Gerrit project has no branch, but it has refs/meta/config.
	config := filepath.Join(t.TempDir(), "config")
	gittest.Run(t, "init", "--quiet", "-b", "main", config)
	gittest.CommitBlob(t, config, "project.config", 10)
	gittest.Run(t, "-C", g.pending, "fetch", "--quiet", config, "main:refs/meta/config")
	gittest.Run(t, "-C", g.pending, "symbolic-ref", "HEAD", "refs/heads/master")

	return g
}

func (g *fakeGerrit) createRepository() error {
	if err := os.MkdirAll(filepath.Dir(g.bare), 0o700); err != nil {
		return err
	}

	return os.Rename(g.pending, g.bare)
}

func (g *fakeGerrit) exists() bool {
	_, err := os.Stat(g.bare)

	return err == nil
}

func (g *fakeGerrit) setHead(body io.Reader) int {
	in := struct {
		Ref string `json:"ref"`
	}{}
	if err := json.NewDecoder(body).Decode(&in); err != nil {
		return http.StatusBadRequest
	}

	if _, err := os.Stat(filepath.Join(g.bare, in.Ref)); err != nil {
		return http.StatusUnprocessableEntity
	}

	if err := os.WriteFile(filepath.Join(g.bare, "HEAD"), []byte("ref: "+in.Ref+"\n"), 0o600); err != nil {
		return http.StatusInternalServerError
	}

	return http.StatusOK
}

func (g *fakeGerrit) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()

	call := r.Method + " " + r.RequestURI
	g.calls = append(g.calls, call)

	status, fixed := g.answers[call]
	delete(g.answers, call)

	switch {
	case fixed:
	case call == gerritExists && g.exists():
		status = http.StatusOK
	case call == gerritCreate && g.exists():
		status = http.StatusConflict
	case call == gerritCreate:
		status = http.StatusCreated

		if err := g.createRepository(); err != nil {
			status = http.StatusInternalServerError
		}
	case call == gerritSetHead && g.exists():
		status = g.setHead(r.Body)
	default:
		status = http.StatusNotFound
	}

	w.WriteHeader(status)

	if status < http.StatusBadRequest {
		_, _ = io.WriteString(w, ")]}'\n{}\n")

		return
	}

	_, _ = fmt.Fprintf(w, "refused by Gerrit, %s", r.Header.Get("Authorization"))
}

func (g *fakeGerrit) answer(call string, status int) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.answers[call] = status
}

func (g *fakeGerrit) reset() {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.calls = nil
}

func (g *fakeGerrit) requests() []string {
	g.mu.Lock()
	defer g.mu.Unlock()

	return append([]string{}, g.calls...)
}

type gerritCodebase struct {
	gerrit    *fakeGerrit
	seed      string
	codebase  *codebaseApi.Codebase
	k8sClient client.Client
	handler   *PutProject
}

// The SSH client of Gerrit and the API client of the other Git providers fail the test on each call.
func newGerritCodebase(t *testing.T, strategy codebaseApi.Strategy) *gerritCodebase {
	t.Helper()
	t.Setenv(util.WorkDirEnv, t.TempDir())

	g := newFakeGerrit(t)

	c := &gerritCodebase{
		gerrit: g,
		codebase: &codebaseApi.Codebase{
			ObjectMeta: metav1.ObjectMeta{Name: "test-app", Namespace: modeTestNamespace},
			Spec: codebaseApi.CodebaseSpec{
				Strategy:      strategy,
				GitServer:     "gerrit",
				GitUrlPath:    "/group/test-app",
				DefaultBranch: "main",
				EmptyProject:  strategy == codebaseApi.Create,
			},
		},
	}

	if strategy == codebaseApi.Clone {
		c.seed = newOutsideRepository(t, g.srv)
		c.codebase.Spec.Repository = &codebaseApi.Repository{Url: g.srv.URL + "/outside/app.git"}
	}

	gitServer := localGitServer(t, g.srv)
	gitServer.Name = "gerrit"
	gitServer.Spec.GitProvider = codebaseApi.GitProviderGerrit
	gitServer.Spec.SecretRef.Name = "ci-gerrit"

	c.k8sClient = fake.NewClientBuilder().
		WithScheme(modeTestScheme(t)).
		WithObjects(c.codebase, gitServer, fullGitServerSecret("ci-gerrit")).
		WithStatusSubresource(c.codebase).
		Build()

	c.handler = NewPutProject(
		c.k8sClient,
		gerritMocks.NewMockClient(t),
		gerrit.NewRESTClient(resty.NewWithClient(g.srv.Client())),
		func(*codebaseApi.GitServer, string) (gitprovider.GitProjectProvider, error) {
			return mocks.NewMockGitProjectProvider(t), nil
		},
		func(cfg gitproviderv2.Config) gitproviderv2.Git {
			assert.Empty(t, cfg.SSHKey)
			assert.Empty(t, cfg.SSHUser)

			return gitproviderv2.NewGitProviderFactory(cfg)
		},
	)

	return c
}

func (c *gerritCodebase) serve() error {
	return c.handler.ServeRequest(ctrl.LoggerInto(context.Background(), logr.Discard()), c.codebase)
}

func (c *gerritCodebase) requirePushed(t *testing.T) {
	t.Helper()

	got := &codebaseApi.Codebase{}
	require.NoError(t, c.k8sClient.Get(context.Background(), client.ObjectKeyFromObject(c.codebase), got))
	require.Equal(t, util.ProjectPushedStatus, got.Status.Git)

	assert.Equal(t, "refs/heads/main", gittest.Run(t, "-C", c.gerrit.bare, "symbolic-ref", "HEAD"))

	if c.codebase.Spec.Strategy == codebaseApi.Clone {
		assert.Equal(t, gittest.Refs(t, c.seed), gittest.Refs(t, c.gerrit.bare))

		return
	}

	assert.Equal(t, "refs/heads/main",
		gittest.Run(t, "-C", c.gerrit.bare, "for-each-ref", "--format=%(refname)", "refs/heads", "refs/tags"))
}

func TestPutProject_ServeRequest_GerritSecretRef(t *testing.T) {
	for _, strategy := range []codebaseApi.Strategy{codebaseApi.Create, codebaseApi.Clone} {
		t.Run(string(strategy)+": absent project", func(t *testing.T) {
			c := newGerritCodebase(t, strategy)
			// Smaller than the clone source: the push needs batches.
			gittest.Run(t, "-C", c.gerrit.pending, "config", "receive.maxInputSize", "260000")

			require.NoError(t, c.serve())
			c.requirePushed(t)
			assert.Equal(t, []string{gerritExists, gerritCreate, gerritSetHead}, c.gerrit.requests())
		})

		t.Run(string(strategy)+": project exists", func(t *testing.T) {
			c := newGerritCodebase(t, strategy)
			require.NoError(t, c.gerrit.createRepository())

			require.NoError(t, c.serve())
			c.requirePushed(t)
			assert.Equal(t, []string{gerritExists, gerritSetHead}, c.gerrit.requests())
		})
	}

	t.Run("create: conflict at project create", func(t *testing.T) {
		c := newGerritCodebase(t, codebaseApi.Create)
		require.NoError(t, c.gerrit.createRepository())
		c.gerrit.answer(gerritExists, http.StatusNotFound)

		require.NoError(t, c.serve())
		c.requirePushed(t)
		assert.Equal(t, []string{gerritExists, gerritCreate, gerritExists, gerritSetHead}, c.gerrit.requests())
	})

	t.Run("import: no request", func(t *testing.T) {
		c := newGerritCodebase(t, codebaseApi.Import)

		require.NoError(t, c.serve())
		assert.Empty(t, c.gerrit.requests())
	})
}

func TestPutProject_ServeRequest_GerritSecretRef_SecondReconcile(t *testing.T) {
	tests := []struct {
		name       string
		strategy   codebaseApi.Strategy
		failedCall string
		status     int
		wantRetry  []string
	}{
		{
			name:       "create: check refused",
			strategy:   codebaseApi.Create,
			failedCall: gerritExists,
			status:     http.StatusUnauthorized,
			wantRetry:  []string{gerritExists, gerritCreate, gerritSetHead},
		},
		{
			name:       "create: project create refused",
			strategy:   codebaseApi.Create,
			failedCall: gerritCreate,
			status:     http.StatusForbidden,
			wantRetry:  []string{gerritExists, gerritCreate, gerritSetHead},
		},
		{
			name:       "create: conflict with a project name in other letter case",
			strategy:   codebaseApi.Create,
			failedCall: gerritCreate,
			status:     http.StatusConflict,
			wantRetry:  []string{gerritExists, gerritCreate, gerritSetHead},
		},
		{
			name:       "create: set HEAD failed after the push",
			strategy:   codebaseApi.Create,
			failedCall: gerritSetHead,
			status:     http.StatusServiceUnavailable,
			wantRetry:  []string{gerritSetHead},
		},
		{
			name:       "clone: project create refused",
			strategy:   codebaseApi.Clone,
			failedCall: gerritCreate,
			status:     http.StatusForbidden,
			wantRetry:  []string{gerritExists, gerritCreate, gerritSetHead},
		},
		{
			name:       "clone: set HEAD failed after the push",
			strategy:   codebaseApi.Clone,
			failedCall: gerritSetHead,
			status:     http.StatusServiceUnavailable,
			wantRetry:  []string{gerritSetHead},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newGerritCodebase(t, tt.strategy)
			c.gerrit.answer(tt.failedCall, tt.status)

			require.Error(t, c.serve())
			assert.Equal(t, util.StatusFailed, c.codebase.Status.Status)
			assert.Contains(t, c.codebase.Status.DetailedMessage, fmt.Sprintf("HTTP status %d", tt.status))
			assert.Contains(t, c.codebase.Status.DetailedMessage, "refused by Gerrit")
			assert.NotContains(t, c.codebase.Status.DetailedMessage, "tkn")
			// base64 of "bot:tkn".
			assert.NotContains(t, c.codebase.Status.DetailedMessage, "Ym90OnRrbg==")

			c.gerrit.reset()
			require.NoError(t, c.serve())
			c.requirePushed(t)
			assert.Equal(t, tt.wantRetry, c.gerrit.requests())
		})
	}
}

func TestPutProject_ServeRequest_GerritSecretRef_EmptyUsername(t *testing.T) {
	c := newGerritCodebase(t, codebaseApi.Create)

	secret := &corev1.Secret{}
	require.NoError(t, c.k8sClient.Get(context.Background(),
		client.ObjectKey{Namespace: modeTestNamespace, Name: "ci-gerrit"}, secret))

	secret.Data[util.GitServerSecretUserNameField] = nil
	require.NoError(t, c.k8sClient.Update(context.Background(), secret))

	require.ErrorContains(t, c.serve(), "GitServer secret ci-gerrit has no value for required keys: username")
	assert.Empty(t, c.gerrit.requests())
}
