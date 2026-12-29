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
) (cl client.Client, start func()) {
	t.Helper()

	testEnv := &envtest.Environment{CRDDirectoryPaths: crdPaths, ErrorIfCRDPathMissing: true}

	cfg, err := testEnv.Start()
	require.NoError(t, err)

	t.Cleanup(func() { assert.NoError(t, testEnv.Stop()) })

	cl, err = client.New(cfg, client.Options{Scheme: scheme})
	require.NoError(t, err)

	return cl, func() {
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
	}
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
