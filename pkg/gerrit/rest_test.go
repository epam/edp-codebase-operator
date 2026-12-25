package gerrit

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/go-resty/resty/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	gitproviderv2 "github.com/epam/edp-codebase-operator/v2/pkg/git"
	"github.com/epam/edp-codebase-operator/v2/pkg/gitaccess"
)

const (
	testToken = "s3cr3t+token/"
	// base64 of "edp-ci:s3cr3t+token/".
	testBasic = "ZWRwLWNpOnMzY3IzdCt0b2tlbi8="

	projectURI  = "/a/projects/team%2Fc%2B%2B-app"
	projectInfo = ")]}'\n{\"id\":\"team%2Fc%2B%2B-app\",\"name\":\"team/c++-app\",\"state\":\"ACTIVE\"}\n"
)

func ciSecret(token string) *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "ci-gerrit", Namespace: "default"},
		Data: map[string][]byte{
			"username":     []byte("edp-ci"),
			"token":        []byte(token),
			"secretString": []byte("hook-secret"),
		},
	}
}

func newRESTFixture(t *testing.T, handler http.HandlerFunc) (*RESTClient, *gitaccess.Access, client.Client) {
	t.Helper()

	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)

	u, err := url.Parse(srv.URL)
	require.NoError(t, err)

	port, err := strconv.ParseInt(u.Port(), 10, 32)
	require.NoError(t, err)

	scheme := runtime.NewScheme()
	require.NoError(t, corev1.AddToScheme(scheme))

	k8sClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(ciSecret(testToken)).Build()
	access := gitaccess.NewResolver(k8sClient, gitproviderv2.NewGitProviderFactory).Resolve(&codebaseApi.GitServer{
		ObjectMeta: metav1.ObjectMeta{Name: "gerrit", Namespace: "default"},
		Spec: codebaseApi.GitServerSpec{
			GitProvider: codebaseApi.GitProviderGerrit,
			GitHost:     u.Hostname(),
			HttpsPort:   int32(port),
			SecretRef:   &codebaseApi.GitServerSecretRef{Name: "ci-gerrit"},
		},
	})

	return NewRESTClient(resty.NewWithClient(srv.Client())), access, k8sClient
}

func TestRESTClient_Requests(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		status   int
		answer   string
		call     func(c *RESTClient, access *gitaccess.Access) (bool, error)
		wantLine string
		wantBody string
		want     bool
	}{
		{
			name:     "project exists",
			status:   http.StatusOK,
			answer:   projectInfo,
			call:     projectExists,
			wantLine: "GET " + projectURI,
			want:     true,
		},
		{
			name:     "project is absent",
			status:   http.StatusNotFound,
			answer:   "Not found: team/c++-app",
			call:     projectExists,
			wantLine: "GET " + projectURI,
		},
		{
			name:     "create project",
			status:   http.StatusCreated,
			answer:   projectInfo,
			call:     createProject,
			wantLine: "PUT " + projectURI,
			wantBody: `{}`,
		},
		{
			name:     "set HEAD",
			status:   http.StatusOK,
			answer:   ")]}'\n\"refs/heads/release/1.0\"\n",
			call:     setHead,
			wantLine: "PUT " + projectURI + "/HEAD",
			wantBody: `{"ref":"refs/heads/release/1.0"}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var lines []string

			restClient, access, _ := newRESTFixture(t, func(w http.ResponseWriter, r *http.Request) {
				lines = append(lines, r.Method+" "+r.RequestURI)

				user, token, _ := r.BasicAuth()
				assert.Equal(t, "edp-ci", user)
				assert.Equal(t, testToken, token)

				body, err := io.ReadAll(r.Body)
				assert.NoError(t, err)

				if tt.wantBody == "" {
					assert.Empty(t, body)
				} else {
					assert.JSONEq(t, tt.wantBody, string(body))
					assert.Equal(t, "application/json", r.Header.Get("Content-Type"))
				}

				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.answer)
			})

			got, err := tt.call(restClient, access)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, []string{tt.wantLine}, lines)
		})
	}
}

func TestRESTClient_HTTPError(t *testing.T) {
	t.Parallel()

	calls := map[string]func(*RESTClient, *gitaccess.Access) (bool, error){
		"failed to get Gerrit project team/c++-app":         projectExists,
		"failed to create Gerrit project team/c++-app":      createProject,
		"failed to set HEAD of Gerrit project team/c++-app": setHead,
	}
	answers := map[int]string{
		http.StatusFound:              "",
		http.StatusUnauthorized:       "Unauthorized",
		http.StatusForbidden:          "create project not permitted",
		http.StatusServiceUnavailable: "upstream is down",
	}

	for wantErr, call := range calls {
		for status, answer := range answers {
			t.Run(wantErr+" "+strconv.Itoa(status), func(t *testing.T) {
				t.Parallel()

				restClient, access, _ := newRESTFixture(t, func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/login" {
						w.WriteHeader(http.StatusOK)

						return
					}

					w.Header().Set("Location", "/login")
					w.WriteHeader(status)
					_, _ = io.WriteString(w, answer+" "+r.Header.Get("Authorization")+" "+testToken)
				})

				_, err := call(restClient, access)
				require.ErrorContains(t, err, wantErr)
				require.ErrorContains(t, err, strconv.Itoa(status))
				require.ErrorContains(t, err, answer)
				assert.NotContains(t, err.Error(), testToken)
				assert.NotContains(t, err.Error(), testBasic)
			})
		}
	}
}

func TestRESTClient_SuccessStatusWithoutGuardLine(t *testing.T) {
	t.Parallel()

	calls := map[string]struct {
		call   func(*RESTClient, *gitaccess.Access) (bool, error)
		status int
	}{
		"failed to get Gerrit project team/c++-app":         {call: projectExists, status: http.StatusOK},
		"failed to create Gerrit project team/c++-app":      {call: createProject, status: http.StatusCreated},
		"failed to set HEAD of Gerrit project team/c++-app": {call: setHead, status: http.StatusOK},
	}
	answers := map[string]string{
		"login page":            "<html>Sign in</html>",
		"JSON of a proxy":       `{"error":"login required"}`,
		"guard inside the page": "<html>\n)]}'\n{}</html>",
		"guard without a line":  ")]}'{}",
		"empty":                 "",
	}

	for wantErr, tt := range calls {
		for name, answer := range answers {
			t.Run(wantErr+": "+name, func(t *testing.T) {
				t.Parallel()

				restClient, access, _ := newRESTFixture(t, func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(tt.status)
					_, _ = io.WriteString(w, answer)

					if answer != "" {
						_, _ = io.WriteString(w, r.Header.Get("Authorization")+testToken+strings.Repeat("x", 5000))
					}
				})

				got, err := tt.call(restClient, access)
				require.ErrorContains(t, err, wantErr)
				require.ErrorContains(t, err, "unexpected answer")
				require.ErrorContains(t, err, "HTTP status "+strconv.Itoa(tt.status))
				require.ErrorContains(t, err, answer)
				assert.False(t, got)
				assert.NotContains(t, err.Error(), testToken)
				assert.NotContains(t, err.Error(), testBasic)
				assert.Less(t, len(err.Error()), 2000)
			})
		}
	}
}

func TestRESTClient_CreateProjectConflict(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		checkStatus int
		checkAnswer string
		wantErrs    []string
	}{
		{
			name:        "project exists",
			checkStatus: http.StatusOK,
			checkAnswer: projectInfo,
		},
		{
			name:        "the existing name differs in letter case",
			checkStatus: http.StatusNotFound,
			checkAnswer: "Not found: team/c++-app",
			wantErrs:    []string{"HTTP status 409", "Project already exists"},
		},
		{
			name:        "check fails",
			checkStatus: http.StatusServiceUnavailable,
			checkAnswer: "upstream is down",
			wantErrs:    []string{"HTTP status 409", "Project already exists", "HTTP status 503", "upstream is down"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var lines []string

			restClient, access, _ := newRESTFixture(t, func(w http.ResponseWriter, r *http.Request) {
				lines = append(lines, r.Method+" "+r.RequestURI)

				if r.Method == http.MethodPut {
					w.WriteHeader(http.StatusConflict)
					_, _ = io.WriteString(w, "Project already exists")

					return
				}

				w.WriteHeader(tt.checkStatus)
				_, _ = io.WriteString(w, tt.checkAnswer)
			})

			_, err := createProject(restClient, access)
			if len(tt.wantErrs) == 0 {
				require.NoError(t, err)
			}

			for _, wantErr := range tt.wantErrs {
				require.ErrorContains(t, err, wantErr)
			}

			assert.Equal(t, []string{"PUT " + projectURI, "GET " + projectURI}, lines)
		})
	}
}

func TestRESTClient_AnswerSizeLimit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		status  int
		size    int
		wantErr string
	}{
		{name: "large project description", status: http.StatusOK, size: 512 << 10},
		{name: "success over the limit", status: http.StatusOK, size: 2 << 20, wantErr: "HTTP status 200"},
		{name: "error over the limit", status: http.StatusBadGateway, size: 2 << 20, wantErr: "HTTP status 502"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			restClient, access, _ := newRESTFixture(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, ")]}'\n{\"description\":\""+strings.Repeat("x", tt.size)+"\"}\n")
			})

			got, err := projectExists(restClient, access)
			if tt.wantErr == "" {
				require.NoError(t, err)
				assert.True(t, got)

				return
			}

			require.ErrorIs(t, err, resty.ErrResponseBodyTooLarge)
			require.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestRESTClient_ConnectionErrorHasNoToken(t *testing.T) {
	t.Parallel()

	restClient, access, _ := newRESTFixture(t, func(http.ResponseWriter, *http.Request) {
		panic(http.ErrAbortHandler)
	})

	_, err := createProject(restClient, access)
	require.ErrorContains(t, err, "failed to create Gerrit project team/c++-app")
	assert.NotContains(t, err.Error(), testToken)
	assert.NotContains(t, err.Error(), testBasic)
}

func TestRESTClient_ReadsSecretForEachOperation(t *testing.T) {
	t.Parallel()

	var tokens []string

	restClient, access, k8sClient := newRESTFixture(t, func(w http.ResponseWriter, r *http.Request) {
		_, token, _ := r.BasicAuth()
		tokens = append(tokens, token)

		_, _ = io.WriteString(w, projectInfo)
	})

	_, err := projectExists(restClient, access)
	require.NoError(t, err)

	require.NoError(t, k8sClient.Update(context.Background(), ciSecret("rotated")))

	_, err = projectExists(restClient, access)
	require.NoError(t, err)

	require.NoError(t, k8sClient.Update(context.Background(), ciSecret("")))

	_, err = projectExists(restClient, access)
	require.ErrorContains(t, err, "GitServer secret ci-gerrit has no value for required keys: token")

	assert.Equal(t, []string{testToken, "rotated"}, tokens)
}

func TestCheckConnection(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		status  int
		answer  string
		wantErr string
	}{
		{
			name:   "correct credential",
			status: http.StatusOK,
			answer: ")]}'\n{\"_account_id\":1000001}\n",
		},
		{
			name:    "refused credential",
			status:  http.StatusUnauthorized,
			answer:  "Unauthorized",
			wantErr: " refused the credential: HTTP status 401 Unauthorized",
		},
		{
			name:    "login page with a success status",
			status:  http.StatusOK,
			answer:  "<html>Sign in</html>",
			wantErr: " gave an answer that is not from the API: HTTP status 200 OK",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			restClient, access, _ := newRESTFixture(t, func(w http.ResponseWriter, r *http.Request) {
				user, token, _ := r.BasicAuth()
				assert.Equal(t, "edp-ci", user)
				assert.Equal(t, testToken, token)
				assert.Equal(t, "/a/accounts/self", r.RequestURI)

				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.answer)
			})

			err := CheckConnection(context.Background(), access, transportOf(restClient))
			if tt.wantErr == "" {
				require.NoError(t, err)

				return
			}

			require.ErrorContains(t, err, "Gerrit host 127.0.0.1:")
			require.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestCheckConnection_SecretWithoutToken(t *testing.T) {
	t.Parallel()

	restClient, access, k8sClient := newRESTFixture(t, func(http.ResponseWriter, *http.Request) {
		t.Error("a request is sent without a token")
	})
	require.NoError(t, k8sClient.Update(context.Background(), ciSecret("")))

	require.ErrorContains(t, CheckConnection(context.Background(), access, transportOf(restClient)),
		"GitServer secret ci-gerrit has no value for required keys: token")
}

func transportOf(c *RESTClient) *http.Transport {
	return c.http.GetClient().Transport.(*http.Transport)
}

func projectExists(c *RESTClient, access *gitaccess.Access) (bool, error) {
	return c.ProjectExists(context.Background(), access, "team/c++-app")
}

func createProject(c *RESTClient, access *gitaccess.Access) (bool, error) {
	return false, c.CreateProject(context.Background(), access, "team/c++-app")
}

func setHead(c *RESTClient, access *gitaccess.Access) (bool, error) {
	return false, c.SetHead(context.Background(), access, "team/c++-app", "release/1.0")
}
