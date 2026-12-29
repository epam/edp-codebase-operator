package testutils

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/config"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
)

func StartEnvTest(
	t *testing.T,
	scheme *runtime.Scheme,
	namespace string,
	crdPaths []string,
	setup func(mgr ctrl.Manager) error,
) (cl client.Client, start func() client.Reader) {
	t.Helper()

	testEnv := &envtest.Environment{CRDDirectoryPaths: crdPaths, ErrorIfCRDPathMissing: true}

	cfg, err := testEnv.Start()
	require.NoError(t, err)

	t.Cleanup(func() { assert.NoError(t, testEnv.Stop()) })

	cl, err = client.New(cfg, client.Options{Scheme: scheme})
	require.NoError(t, err)

	return cl, func() client.Reader {
		t.Helper()

		mgr, err := ctrl.NewManager(cfg, ctrl.Options{
			Scheme:  scheme,
			Metrics: metricsserver.Options{BindAddress: "0"},
			Cache:   cache.Options{DefaultNamespaces: map[string]cache.Config{namespace: {}}},
			// go test -count runs the test more than one time in one process.
			Controller: config.Controller{SkipNameValidation: ptr.To(true)},
		})
		require.NoError(t, err)
		require.NoError(t, setup(mgr))

		ctx, cancel := context.WithCancel(context.Background())
		stopped := make(chan error, 1)

		go func() { stopped <- mgr.Start(ctx) }()

		t.Cleanup(func() {
			cancel()
			assert.NoError(t, <-stopped)
		})

		return mgr.GetClient()
	}
}

// WaitForCache must run before a change of another kind that starts a reconcile of obj:
// the manager has one watch for each kind, and the events of two watches have no order.
func WaitForCache(t *testing.T, cl client.Client, cached client.Reader, obj client.Object) {
	t.Helper()

	const (
		tick    = 50 * time.Millisecond
		timeout = 30 * time.Second
	)

	key := client.ObjectKeyFromObject(obj)
	inCache := obj.DeepCopyObject().(client.Object)

	require.Eventually(t, func() bool {
		return cl.Get(context.Background(), key, obj) == nil &&
			cached.Get(context.Background(), key, inCache) == nil &&
			obj.GetResourceVersion() == inCache.GetResourceVersion()
	}, timeout, tick)
}

func WaitForIdle(t *testing.T, cl client.Client, obj client.Object) {
	t.Helper()

	const (
		idleTime = time.Second
		timeout  = 20 * time.Second
	)

	var resourceVersion string

	require.Eventually(t, func() bool {
		if err := cl.Get(context.Background(), client.ObjectKeyFromObject(obj), obj); err != nil {
			return false
		}

		idle := obj.GetResourceVersion() == resourceVersion
		resourceVersion = obj.GetResourceVersion()

		return idle
	}, timeout, idleTime)
}
