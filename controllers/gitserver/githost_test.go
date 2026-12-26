package gitserver

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	"github.com/epam/edp-codebase-operator/v2/pkg/testutils"
)

func TestReconcileGitServer_Reconcile_RefusedGitHost(t *testing.T) {
	t.Parallel()

	const (
		hostNameRule  = "GitServer git-server: spec.gitHost must be a host name, without a scheme, a path or credentials"
		bitbucketRule = "GitServer git-server: spec.gitHost must be bitbucket.org for Bitbucket"
	)

	tests := []struct {
		name      string
		gitHost   string
		providers []string
		wantError string
	}{
		{name: "http scheme", gitHost: "http://bot:h0st-s3cret@git.example.com", wantError: hostNameRule},
		{name: "https scheme", gitHost: "https://git.example.com", wantError: hostNameRule},
		{name: "path", gitHost: "git.example.com/h0st-s3cret", wantError: hostNameRule},
		{name: "credentials", gitHost: "bot:h0st-s3cret@git.example.com", wantError: hostNameRule},
		{
			name:      "other Bitbucket host",
			gitHost:   "h0st-s3cret.example.com",
			providers: []string{codebaseApi.GitProviderBitbucket},
			wantError: bitbucketRule,
		},
	}

	for _, tt := range tests {
		providers := tt.providers
		if providers == nil {
			providers = []string{
				codebaseApi.GitProviderGithub,
				codebaseApi.GitProviderGitlab,
				codebaseApi.GitProviderGerrit,
				codebaseApi.GitProviderBitbucket,
			}
		}

		for _, provider := range providers {
			for field, gs := range map[string]*codebaseApi.GitServer{
				"secretRef":        secretRefGitServer(provider),
				"nameSshKeySecret": sshKeyGitServer(provider),
			} {
				t.Run(tt.name+": "+provider+" with "+field, func(t *testing.T) {
					t.Parallel()

					var requests atomic.Int32

					transport := testutils.NewHTTPSTransport(t, func(w http.ResponseWriter, r *http.Request) {
						requests.Add(1)
						answerProviderCall(w, r)
					})

					gs.Spec.GitHost = tt.gitHost
					gs.Status.Connected = true

					secret := gitSecret(map[string]string{
						"token": checkToken, "username": "bot", "secretString": "s", "id_rsa": testKey,
					})
					cl := newGitServerClient(t, gs, secret)

					got, result, logText := reconcileWithLog(t, cl, gs, transport)

					assert.Equal(t, tt.wantError, got.Status.Error)
					assert.Equal(t, "failed", got.Status.Status)
					assert.False(t, got.Status.Connected)
					assert.Equal(t, defaultRequeueTime, result.RequeueAfter)
					assert.Zero(t, requests.Load())
					assert.NotContains(t, logText, "h0st-s3cret")

					gotSecret := &corev1.Secret{}
					require.NoError(t, cl.Get(context.Background(), client.ObjectKeyFromObject(secret), gotSecret))
					assert.Equal(t, "999", gotSecret.ResourceVersion, "the secret has a write")
				})
			}
		}
	}
}
