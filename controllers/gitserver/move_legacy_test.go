package gitserver

import (
	"context"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
)

func TestReconcileGitServer_PatchCommandMovesLegacyGitServer(t *testing.T) {
	ctx := context.Background()
	patchCommand := regexp.MustCompile(`(?m)^kubectl patch gitserver (\S+) -n (\S+) --type merge -p '(.+)'$`)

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

	cl, err := client.New(cfg, client.Options{Scheme: scheme})
	require.NoError(t, err)

	secret := gitSecret(map[string]string{"token": "t", "username": "u", "secretString": "s"})
	secret.Namespace = "default"
	require.NoError(t, cl.Create(ctx, secret))

	for _, provider := range []string{
		codebaseApi.GitProviderGithub,
		codebaseApi.GitProviderGitlab,
		codebaseApi.GitProviderGerrit,
		codebaseApi.GitProviderBitbucket,
	} {
		t.Run(provider, func(t *testing.T) {
			gs := legacyGitServer(provider)
			gs.Name = provider
			gs.Namespace = secret.Namespace
			require.NoError(t, cl.Create(ctx, gs))

			got := reconcileGitServer(t, cl, gs)
			require.False(t, got.Status.Connected)

			command := patchCommand.FindStringSubmatch(got.Status.Error)
			require.NotNil(t, command, "no patch command in: %s", got.Status.Error)
			require.Equal(t, []string{gs.Name, gs.Namespace}, command[1:3])
			require.NoError(t, cl.Patch(ctx, got, client.RawPatch(types.MergePatchType, []byte(command[3]))))

			wantSpec := gs.Spec
			wantSpec.SecretRef = &codebaseApi.GitServerSecretRef{Name: secret.Name}

			got = reconcileGitServer(t, cl, gs)

			assert.Equal(t, wantSpec, got.Spec)
			assert.Empty(t, got.Status.Error)
			assert.True(t, got.Status.Connected)
		})
	}
}
