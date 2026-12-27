package gitserver

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"sync"
	"testing"

	"github.com/go-logr/logr/funcr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	"github.com/epam/edp-codebase-operator/v2/pkg/testutils"
)

const (
	checkToken = "s3cr3t-token"
	// base64 of "bot:s3cr3t-token".
	checkBasic = "Ym90OnMzY3IzdC10b2tlbg=="
)

var providerAnswers = map[string]string{
	"api.github.com /installation/repositories?per_page=1":         `{"total_count":1,"repositories":[{"id":1}]}`,
	"git.example.com /api/v3/installation/repositories?per_page=1": `{"total_count":0,"repositories":[]}`,
	"git.example.com /api/v4/personal_access_tokens/self":          `{"id":4,"active":true,"scopes":["api"]}`,
	"api.bitbucket.org /2.0/user/workspaces":                       `{"pagelen":10,"values":[]}`,
	"git.example.com /a/accounts/self":                             ")]}'\n{\"_account_id\":1000001,\"name\":\"bot\"}\n",
}

func checkCall(r *http.Request) string {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}

	return host + " " + r.RequestURI
}

func answerProviderCall(w http.ResponseWriter, r *http.Request) {
	answer, ok := providerAnswers[checkCall(r)]
	if !ok {
		w.WriteHeader(http.StatusNotFound)

		return
	}

	_, _ = io.WriteString(w, answer)
}

func checkGitServerFor(provider string) *codebaseApi.GitServer {
	gs := secretRefGitServer(provider)
	if provider == codebaseApi.GitProviderGithub {
		gs.Spec.GitHost = "github.com"
	}

	return gs
}

func reconcileWithLog(
	t *testing.T,
	cl client.Client,
	gs *codebaseApi.GitServer,
	transport *http.Transport,
) (got *codebaseApi.GitServer, result reconcile.Result, logText string) {
	t.Helper()

	var log bytes.Buffer

	logger := funcr.New(func(prefix, args string) {
		log.WriteString(prefix + " " + args + "\n")
	}, funcr.Options{Verbosity: 10})

	r := NewReconcileGitServer(cl)
	r.transport = transport

	result, err := r.Reconcile(ctrl.LoggerInto(context.Background(), logger),
		reconcile.Request{NamespacedName: client.ObjectKeyFromObject(gs)})
	require.NoError(t, err)

	got = &codebaseApi.GitServer{}
	require.NoError(t, cl.Get(context.Background(), client.ObjectKeyFromObject(gs), got))

	return got, result, log.String()
}

func TestReconcileGitServer_Reconcile_ConnectionCheck(t *testing.T) {
	t.Parallel()

	tests := []struct {
		provider   string
		wantCall   string
		authHeader string
		wantAuth   string
		wantName   string
	}{
		{
			provider:   codebaseApi.GitProviderGithub,
			wantCall:   "api.github.com /installation/repositories?per_page=1",
			authHeader: "Authorization",
			wantAuth:   "Bearer " + checkToken,
			wantName:   "GitHub host api.github.com",
		},
		{
			provider:   codebaseApi.GitProviderGitlab,
			wantCall:   "git.example.com /api/v4/personal_access_tokens/self",
			authHeader: "PRIVATE-TOKEN",
			wantAuth:   checkToken,
			wantName:   "GitLab host git.example.com:443",
		},
		{
			provider:   codebaseApi.GitProviderBitbucket,
			wantCall:   "api.bitbucket.org /2.0/user/workspaces",
			authHeader: "Authorization",
			wantAuth:   "Bearer " + checkToken,
			wantName:   "Bitbucket host api.bitbucket.org",
		},
		{
			provider:   codebaseApi.GitProviderGerrit,
			wantCall:   "git.example.com /a/accounts/self",
			authHeader: "Authorization",
			wantAuth:   "Basic " + checkBasic,
			wantName:   "Gerrit host git.example.com",
		},
	}

	answers := []struct {
		name      string
		write     func(w http.ResponseWriter, r *http.Request)
		wantError string
	}{
		{name: "correct credential"},
		{
			name:      "refused credential",
			write:     echoCredential(http.StatusUnauthorized),
			wantError: " refused the credential: HTTP status 401 Unauthorized",
		},
	}

	for _, tt := range tests {
		for _, answer := range answers {
			t.Run(tt.provider+": "+answer.name, func(t *testing.T) {
				t.Parallel()

				var (
					mu    sync.Mutex
					calls []string
					auth  []string
				)

				transport := testutils.NewHTTPSTransport(t, func(w http.ResponseWriter, r *http.Request) {
					mu.Lock()

					calls = append(calls, r.Method+" "+checkCall(r))
					auth = append(auth, r.Header.Get(tt.authHeader))
					mu.Unlock()

					if answer.write != nil {
						answer.write(w, r)

						return
					}

					answerProviderCall(w, r)
				})

				gs := checkGitServerFor(tt.provider)
				cl := newGitServerClient(t, gs, gitSecret(map[string]string{
					"token": checkToken, "username": "bot", "secretString": "hook-s3cr3t",
				}))

				got, result, logText := reconcileWithLog(t, cl, gs, transport)

				wantError := ""
				wantRequeue := successRequeueTime

				if answer.wantError != "" {
					wantError = tt.wantName + answer.wantError
					wantRequeue = defaultRequeueTime
				}

				assert.Equal(t, wantError, got.Status.Error)
				assert.Equal(t, wantError == "", got.Status.Connected)
				assert.Equal(t, wantError == "", got.Status.IsSuccess())
				assert.Equal(t, wantRequeue, result.RequeueAfter)
				assert.Equal(t, []string{"GET " + tt.wantCall}, calls)
				assert.Equal(t, []string{tt.wantAuth}, auth)
				assertNoCredential(t, got.Status.Error+logText)
			})
		}
	}
}

func echoCredential(status int) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		credential := r.Header.Get("Authorization") + r.Header.Get("PRIVATE-TOKEN") + checkToken

		w.Header().Set("Location", "https://sso.example.com/?token="+credential)
		w.Header().Set("X-Request", credential)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `<html>`+credential+`</html>`)
	}
}

func assertNoCredential(t *testing.T, text string) {
	t.Helper()

	for _, secret := range []string{checkToken, checkBasic, "hook-s3cr3t", "<html>"} {
		assert.NotContains(t, text, secret)
	}
}
