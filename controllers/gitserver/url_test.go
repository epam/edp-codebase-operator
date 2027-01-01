package gitserver

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	"github.com/epam/edp-codebase-operator/v2/pkg/testutils"
)

type secretReadCounter struct {
	client.Client
	reads atomic.Int32
}

func (c *secretReadCounter) Get(
	ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption,
) error {
	if _, ok := obj.(*corev1.Secret); ok {
		c.reads.Add(1)
	}

	return c.Client.Get(ctx, key, obj, opts...)
}

func TestReconcileGitServer_Reconcile_RefusedURL(t *testing.T) {
	t.Parallel()

	for name, serverURL := range map[string]string{
		"credentials": "https://bot:h0st-s3cret@git.example.com",
		"empty":       "",
	} {
		for _, provider := range []string{
			codebaseApi.GitProviderGithub,
			codebaseApi.GitProviderGitlab,
			codebaseApi.GitProviderGerrit,
			codebaseApi.GitProviderBitbucket,
		} {
			for form, gs := range map[string]*codebaseApi.GitServer{
				"secretRef":    secretRefGitServer(provider),
				"no secretRef": noSecretRefGitServer(provider),
			} {
				t.Run(name+": "+provider+", "+form, func(t *testing.T) {
					t.Parallel()

					var requests atomic.Int32

					transport := testutils.NewHTTPSTransport(t, func(w http.ResponseWriter, r *http.Request) {
						requests.Add(1)
						answerProviderCall(w, r)
					})

					gs.Spec.URL = serverURL
					gs.Status.Connected = true

					secret := gitSecret(map[string]string{
						"token": checkToken, "username": "bot", "secretString": "s",
					})
					cl := &secretReadCounter{Client: newGitServerClient(t, gs, secret)}

					got, result, logText := reconcileWithLog(t, cl, gs, transport)

					wantStatus := gs.CheckURL().Error()
					if _, err := gs.GetSecretName(); err != nil {
						wantStatus += "\n" + err.Error()
					}

					assert.Equal(t, wantStatus, got.Status.Error)
					assert.Equal(t, "failed", got.Status.Status)
					assert.False(t, got.Status.Connected)
					assert.Equal(t, defaultRequeueTime, result.RequeueAfter)
					assert.Zero(t, requests.Load())
					assert.Zero(t, cl.reads.Load(), "the secret is read")
					assert.NotContains(t, logText, "h0st-s3cret")
				})
			}
		}
	}
}
