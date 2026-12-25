package gitserver

import (
	"context"
	"net/http"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	routeApi "github.com/openshift/api/route/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	tektonTriggersApi "github.com/tektoncd/triggers/pkg/apis/triggers/v1beta1"
	corev1 "k8s.io/api/core/v1"
	networkingV1 "k8s.io/api/networking/v1"
	metaV1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/config"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	cdPipeApi "github.com/epam/edp-cd-pipeline-operator/v2/api/v1"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	"github.com/epam/edp-codebase-operator/v2/controllers/integrationsecret"
	"github.com/epam/edp-codebase-operator/v2/pkg/managercache"
	"github.com/epam/edp-codebase-operator/v2/pkg/testutils"
)

func TestReconcileGitServer_SecretChangeStartsReconcile(t *testing.T) {
	const (
		namespace = "default"
		goodToken = "good-token"
		// Shorter than defaultRequeueTime: a periodic reconcile cannot pass the test.
		eventTimeout = 10 * time.Second
		quietTime    = 2 * time.Second
		tick         = 50 * time.Millisecond
	)

	testEnv := &envtest.Environment{
		CRDDirectoryPaths:     []string{filepath.Join("..", "..", "config", "crd", "bases")},
		ErrorIfCRDPathMissing: true,
	}

	cfg, err := testEnv.Start()
	require.NoError(t, err)

	t.Cleanup(func() { assert.NoError(t, testEnv.Stop()) })

	scheme := runtime.NewScheme()
	require.NoError(t, corev1.AddToScheme(scheme))
	require.NoError(t, codebaseApi.AddToScheme(scheme))
	require.NoError(t, cdPipeApi.AddToScheme(scheme))
	require.NoError(t, networkingV1.AddToScheme(scheme))
	require.NoError(t, routeApi.AddToScheme(scheme))
	require.NoError(t, gatewayv1.Install(scheme))
	require.NoError(t, tektonTriggersApi.AddToScheme(scheme))

	cacheOptions, clientOptions := managercache.Options(namespace)
	// A read of a type that has no informer fails. The default starts an informer.
	cacheOptions.ReaderFailOnMissingInformer = true

	mgr, err := ctrl.NewManager(cfg, ctrl.Options{
		Scheme:  scheme,
		Metrics: metricsserver.Options{BindAddress: "0"},
		Cache:   cacheOptions,
		Client:  clientOptions,
		// go test -count runs the test more than one time in one process.
		Controller: config.Controller{SkipNameValidation: ptr.To(true)},
	})
	require.NoError(t, err)

	var calls atomic.Int32

	r := NewReconcileGitServer(mgr.GetClient())
	r.transport = testutils.NewHTTPSTransport(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)

		if r.Header.Get("PRIVATE-TOKEN") != goodToken {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}

		answerProviderCall(w, r)
	})
	require.NoError(t, r.SetupWithManager(mgr))
	require.NoError(t, integrationsecret.NewReconcileIntegrationSecret(mgr.GetClient()).SetupWithManager(mgr))

	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan error, 1)

	go func() { stopped <- mgr.Start(ctx) }()

	t.Cleanup(func() {
		cancel()
		assert.NoError(t, <-stopped)
	})

	cl, err := client.New(cfg, client.Options{Scheme: scheme})
	require.NoError(t, err)

	// The secrets have no label: the operator accepts a GitServer secret without the repository label.
	secret := func(name, token string) *corev1.Secret {
		return &corev1.Secret{
			ObjectMeta: metaV1.ObjectMeta{
				Name:      name,
				Namespace: namespace,
				Annotations: map[string]string{
					corev1.LastAppliedConfigAnnotation: `{"stringData":{"token":"` + token + `"}}`,
				},
			},
			StringData: map[string]string{"token": token, "username": "bot", "secretString": "s"},
		}
	}
	gitServer := func(name, secretName string) *codebaseApi.GitServer {
		gs := secretRefGitServer(codebaseApi.GitProviderGitlab)
		gs.Name = name
		gs.Namespace = namespace
		gs.Spec.SecretRef.Name = secretName

		return gs
	}
	eventuallyConnected := func(gs *codebaseApi.GitServer, want bool) {
		t.Helper()

		require.Eventually(t, func() bool {
			got := &codebaseApi.GitServer{}
			if err := cl.Get(ctx, client.ObjectKeyFromObject(gs), got); err != nil {
				return false
			}

			return got.Status.Status != "" && got.Status.Connected == want
		}, eventTimeout, tick)
	}
	setToken := func(name, token string) {
		t.Helper()

		require.NoError(t, cl.Update(ctx, secret(name, token)))
	}

	gitlab := gitServer("gitlab", "gitlab-secret")
	started := time.Now()

	require.NoError(t, cl.Create(ctx, gitlab))
	eventuallyConnected(gitlab, false)

	require.NoError(t, cl.Create(ctx, secret("gitlab-secret", goodToken)))
	eventuallyConnected(gitlab, true)

	secretKey := client.ObjectKey{Namespace: namespace, Name: "gitlab-secret"}

	cachedMetadata := &metaV1.PartialObjectMetadata{}
	cachedMetadata.SetGroupVersionKind(corev1.SchemeGroupVersion.WithKind("Secret"))
	require.NoError(t, mgr.GetCache().Get(ctx, secretKey, cachedMetadata))
	assert.Empty(t, cachedMetadata.Annotations)
	assert.Empty(t, cachedMetadata.ManagedFields)

	var notCached *cache.ErrResourceNotCached

	require.ErrorAs(t, mgr.GetCache().Get(ctx, secretKey, &corev1.Secret{}), &notCached)

	setToken("gitlab-secret", "wrong-token")
	eventuallyConnected(gitlab, false)

	setToken("gitlab-secret", goodToken)
	eventuallyConnected(gitlab, true)

	paused := gitServer("paused", "paused-secret")
	paused.Annotations = map[string]string{"edp.epam.com/paused": "true"}
	require.NoError(t, cl.Create(ctx, paused))
	require.NoError(t, cl.Create(ctx, secret("other-secret", goodToken)))

	setToken("other-secret", "changed-token")
	require.NoError(t, cl.Create(ctx, secret("paused-secret", goodToken)))

	time.Sleep(quietTime)

	// One call for each value of gitlab-secret.
	const wantCalls = 3

	after := calls.Load()

	require.Less(t, time.Since(started), defaultRequeueTime,
		"the test is too slow: a periodic reconcile can change the number of calls")
	require.EqualValues(t, wantCalls, after)

	require.NoError(t, cl.Get(ctx, client.ObjectKeyFromObject(paused), paused))

	paused.Annotations = nil
	require.NoError(t, cl.Update(ctx, paused))
	eventuallyConnected(paused, true)
}
