package gitserver

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metaV1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	"github.com/epam/edp-codebase-operator/v2/pkg/platform"
	"github.com/epam/edp-codebase-operator/v2/pkg/testutils"
	"github.com/epam/edp-codebase-operator/v2/pkg/util"
)

func TestReconcileGitServer_Reconcile_ShouldPassNotFound(t *testing.T) {
	gs := &codebaseApi.GitServer{}

	scheme := runtime.NewScheme()
	scheme.AddKnownTypes(codebaseApi.GroupVersion, gs)
	fakeCl := fake.NewClientBuilder().WithScheme(scheme).WithRuntimeObjects(gs).Build()

	req := reconcile.Request{
		NamespacedName: types.NamespacedName{
			Name:      "NewMockGitServer",
			Namespace: "namespace",
		},
	}

	r := ReconcileGitServer{
		client: fakeCl,
	}

	res, err := r.Reconcile(ctrl.LoggerInto(context.Background(), logr.Discard()), req)

	assert.NoError(t, err)
	assert.Equal(t, time.Duration(0), res.RequeueAfter)
}

func TestReconcileGitServer_Reconcile_ShouldFailNotFound(t *testing.T) {
	scheme := runtime.NewScheme()
	fakeCl := fake.NewClientBuilder().WithScheme(scheme).WithRuntimeObjects().Build()

	req := reconcile.Request{
		NamespacedName: types.NamespacedName{
			Name:      "NewMockGitServer",
			Namespace: "namespace",
		},
	}

	r := ReconcileGitServer{
		client: fakeCl,
	}

	res, err := r.Reconcile(ctrl.LoggerInto(context.Background(), logr.Discard()), req)

	assert.Error(t, err)

	if !strings.Contains(err.Error(), "no kind is registered for the type v1.GitServer") {
		t.Fatalf("wrong error returned: %s", err.Error())
	}

	assert.Equal(t, time.Duration(0), res.RequeueAfter)
}

func TestReconcileGitServer_Reconcile_ShouldFailToGetSecret(t *testing.T) {
	gs := &codebaseApi.GitServer{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "NewMockGitServer",
			Namespace: "namespace",
		},
		Spec: codebaseApi.GitServerSpec{
			URL:       "https://g-host",
			SecretRef: &codebaseApi.GitServerSecretRef{Name: "absent-secret"},
		},
	}
	scheme := runtime.NewScheme()
	require.NoError(t, corev1.AddToScheme(scheme))
	require.NoError(t, codebaseApi.AddToScheme(scheme))

	fakeCl := fake.NewClientBuilder().
		WithScheme(scheme).
		WithRuntimeObjects(gs).
		WithStatusSubresource(gs).
		Build()

	req := reconcile.Request{
		NamespacedName: types.NamespacedName{
			Name:      "NewMockGitServer",
			Namespace: "namespace",
		},
	}

	r := ReconcileGitServer{
		client: fakeCl,
	}

	logger := platform.NewLoggerMock()
	loggerSink, ok := logger.GetSink().(*platform.LoggerMock)
	require.True(t, ok)

	_, err := r.Reconcile(ctrl.LoggerInto(context.Background(), logger), req)

	require.NoError(t, err)
	require.Error(t, loggerSink.LastError())
	assert.Contains(t, loggerSink.LastError().Error(), "failed to get GitServer secret absent-secret")
}

func TestReconcileGitServer_UpdateStatus_ShouldPassWithSuccess(t *testing.T) {
	gs := &codebaseApi.GitServer{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "NewMockGitServer",
			Namespace: "namespace",
		},
		Spec: codebaseApi.GitServerSpec{
			URL: "https://g-host",
		},
	}
	scheme := runtime.NewScheme()
	scheme.AddKnownTypes(codebaseApi.GroupVersion, gs)
	fakeCl := fake.NewClientBuilder().
		WithScheme(scheme).
		WithRuntimeObjects(gs).
		WithStatusSubresource(gs).
		Build()

	r := ReconcileGitServer{
		client: fakeCl,
	}

	err := r.updateGitServerStatus(
		ctrl.LoggerInto(context.Background(), logr.Discard()),
		gs,
		codebaseApi.GitServerStatus{
			Connected: true,
		},
	)

	assert.NoError(t, err)
}

func TestReconcileGitServer_UpdateStatus_Failure(t *testing.T) {
	gs := &codebaseApi.GitServer{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "NewMockGitServer",
			Namespace: "namespace",
		},
		Spec: codebaseApi.GitServerSpec{
			URL: "https://g-host",
		},
	}
	scheme := runtime.NewScheme()
	scheme.AddKnownTypes(codebaseApi.GroupVersion, gs)
	fakeCl := fake.NewClientBuilder().WithScheme(scheme).WithRuntimeObjects(gs).Build()

	r := ReconcileGitServer{
		client: fakeCl,
	}

	err := r.updateGitServerStatus(
		ctrl.LoggerInto(context.Background(), logr.Discard()),
		&codebaseApi.GitServer{},
		codebaseApi.GitServerStatus{
			Connected: true,
		},
	)

	assert.Error(t, err)
}

func TestNewReconcileGitServer(t *testing.T) {
	t.Parallel()

	type args struct {
		c client.Client
	}

	tests := []struct {
		name string
		args args
	}{
		{
			name: "should create new reconciler",
			args: args{
				c: fake.NewClientBuilder().
					WithScheme(runtime.NewScheme()).
					Build(),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			want := &ReconcileGitServer{
				client:    tt.args.c,
				transport: http.DefaultTransport.(*http.Transport),
			}

			got := NewReconcileGitServer(tt.args.c)

			assert.Equal(t, want, got)
		})
	}
}

func reconcileGitServer(t *testing.T, cl client.Client, gs *codebaseApi.GitServer) *codebaseApi.GitServer {
	t.Helper()

	r := NewReconcileGitServer(cl)
	r.transport = testutils.NewHTTPSTransport(t, answerProviderCall)
	req := reconcile.Request{NamespacedName: client.ObjectKeyFromObject(gs)}

	_, err := r.Reconcile(ctrl.LoggerInto(context.Background(), logr.Discard()), req)
	require.NoError(t, err)

	got := &codebaseApi.GitServer{}
	require.NoError(t, cl.Get(context.Background(), req.NamespacedName, got))

	return got
}

func newGitServerClient(t *testing.T, gs *codebaseApi.GitServer, objects ...client.Object) client.Client {
	t.Helper()

	scheme := runtime.NewScheme()
	require.NoError(t, corev1.AddToScheme(scheme))
	require.NoError(t, codebaseApi.AddToScheme(scheme))

	return fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(append(objects, gs)...).
		WithStatusSubresource(gs).
		Build()
}

func secretRefGitServer(provider string) *codebaseApi.GitServer {
	serverURL := "https://git.example.com"
	if provider == codebaseApi.GitProviderBitbucket {
		serverURL = "https://bitbucket.org"
	}

	return &codebaseApi.GitServer{
		ObjectMeta: metaV1.ObjectMeta{Name: "git-server", Namespace: "namespace"},
		Spec: codebaseApi.GitServerSpec{
			URL:         serverURL,
			GitProvider: provider,
			SecretRef:   &codebaseApi.GitServerSecretRef{Name: "git-secret"},
			WebhookUrl:  "https://test-webhook-url",
		},
	}
}

func legacyGitServer(provider string) *codebaseApi.GitServer {
	gs := secretRefGitServer(provider)
	gs.Spec.SecretRef = nil
	gs.Spec.NameSshKeySecret = "git-secret"
	gs.Spec.GitUser = "git"
	gs.Spec.SshPort = 22

	return gs
}

func gitSecret(data map[string]string) *corev1.Secret {
	secret := &corev1.Secret{
		ObjectMeta: metaV1.ObjectMeta{Name: "git-secret", Namespace: "namespace"},
		Data:       map[string][]byte{},
	}

	for k, v := range data {
		secret.Data[k] = []byte(v)
	}

	return secret
}

func TestReconcileGitServer_Reconcile_RequiredSecretKeys(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		provider  string
		data      map[string]string
		wantError string
	}{
		{
			name:      "github: all keys missing",
			provider:  codebaseApi.GitProviderGithub,
			data:      map[string]string{},
			wantError: "GitServer secret git-secret has no value for required keys: token, username, secretString",
		},
		{
			name:      "gitlab: empty username",
			provider:  codebaseApi.GitProviderGitlab,
			data:      map[string]string{"token": "t", "username": "", "secretString": "s"},
			wantError: "GitServer secret git-secret has no value for required keys: username",
		},
		{
			name:      "gerrit: all keys missing",
			provider:  codebaseApi.GitProviderGerrit,
			data:      map[string]string{},
			wantError: "GitServer secret git-secret has no value for required keys: token, username, secretString",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			gs := secretRefGitServer(tt.provider)

			got := reconcileGitServer(t, newGitServerClient(t, gs, gitSecret(tt.data)), gs)

			assert.Equal(t, tt.wantError, got.Status.Error)
			assert.False(t, got.Status.IsSuccess())
			assert.False(t, got.Status.Connected)
		})
	}
}

func TestReconcileGitServer_Reconcile_NoSecretRef(t *testing.T) {
	t.Parallel()

	const (
		noSecretRef = "GitServer has no secretRef. "
		github      = "GitServer has no secretRef: GitHub requires a GitHub App. "
		gerrit      = "GitServer has no secretRef: HTTPS is required for Gerrit. "
		action      = "Set spec.secretRef.name to the name of the GitServer secret.\n"
		command     = "Run:\n" +
			`kubectl patch gitserver git-server -n namespace --type merge -p '{"spec":{"secretRef":{"name":"git-secret"}}}'` +
			"\n"
		keys          = "The secret must have the keys token, username and secretString. "
		githubKeys    = "The secret must come from a GitHub App and have the keys token, username and secretString. "
		bitbucketKeys = keys + "The key token must have the raw API token. "
		guide         = "See https://docs.kuberocketci.io/docs/operator-guide/upgrade/upgrade-krci-3.18"
	)

	tests := []struct {
		name       string
		provider   string
		secretName string
		wantError  string
	}{
		{
			name:       "github: legacy",
			provider:   codebaseApi.GitProviderGithub,
			secretName: "git-secret",
			wantError:  github + command + githubKeys + guide,
		},
		{
			name:       "gerrit: legacy",
			provider:   codebaseApi.GitProviderGerrit,
			secretName: "git-secret",
			wantError:  gerrit + command + keys + guide,
		},
		{
			name:       "gitlab: legacy",
			provider:   codebaseApi.GitProviderGitlab,
			secretName: "git-secret",
			wantError:  noSecretRef + command + keys + guide,
		},
		{
			name:       "bitbucket: legacy",
			provider:   codebaseApi.GitProviderBitbucket,
			secretName: "git-secret",
			wantError:  noSecretRef + command + bitbucketKeys + guide,
		},
		{
			name:       "legacy with a secret name that is not safe in a shell command",
			provider:   codebaseApi.GitProviderGitlab,
			secretName: `x'; kubectl delete ns default; '`,
			wantError:  noSecretRef + action + keys + guide,
		},
		{
			name:      "github: no secret name",
			provider:  codebaseApi.GitProviderGithub,
			wantError: github + action + githubKeys + guide,
		},
		{
			name:      "gerrit: no secret name",
			provider:  codebaseApi.GitProviderGerrit,
			wantError: gerrit + action + keys + guide,
		},
		{
			name:      "gitlab: no secret name",
			provider:  codebaseApi.GitProviderGitlab,
			wantError: noSecretRef + action + keys + guide,
		},
		{
			name:      "bitbucket: no secret name",
			provider:  codebaseApi.GitProviderBitbucket,
			wantError: noSecretRef + action + bitbucketKeys + guide,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var requests atomic.Int32

			transport := testutils.NewHTTPSTransport(t, func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				answerProviderCall(w, r)
			})

			gs := legacyGitServer(tt.provider)
			gs.Spec.NameSshKeySecret = tt.secretName
			gs.Status.Connected = true

			// The secret has no required key: a key check gives another error.
			got, result, _ := reconcileWithLog(t, newGitServerClient(t, gs, gitSecret(nil)), gs, transport)

			assert.Equal(t, "failed", got.Status.Status)
			assert.False(t, got.Status.Connected)
			assert.Equal(t, tt.wantError, got.Status.Error)
			assert.Equal(t, defaultRequeueTime, result.RequeueAfter)
			assert.Zero(t, requests.Load())
		})
	}
}

func TestReconcileGitServer_Reconcile_OldFieldsHaveNoEffect(t *testing.T) {
	t.Parallel()

	for _, provider := range []string{
		codebaseApi.GitProviderGithub,
		codebaseApi.GitProviderGitlab,
		codebaseApi.GitProviderGerrit,
		codebaseApi.GitProviderBitbucket,
	} {
		t.Run(provider, func(t *testing.T) {
			t.Parallel()

			gs := secretRefGitServer(provider)
			gs.Spec.NameSshKeySecret = "absent-secret"
			gs.Spec.GitUser = "other-user"
			gs.Spec.SshPort = 1
			secret := gitSecret(map[string]string{"token": "t", "username": "u", "secretString": "s"})

			got := reconcileGitServer(t, newGitServerClient(t, gs, secret), gs)

			assert.Empty(t, got.Status.Error)
			assert.True(t, got.Status.Connected)
		})
	}
}

func TestReconcileGitServer_Reconcile_MissingSecret(t *testing.T) {
	t.Parallel()

	gs := secretRefGitServer(codebaseApi.GitProviderGitlab)
	got := reconcileGitServer(t, newGitServerClient(t, gs), gs)

	assert.Equal(t, "failed", got.Status.Status)
	assert.Contains(t, got.Status.Error, "failed to get GitServer secret git-secret")
}

func TestReconcileGitServer_Reconcile_AddedKeyClearsStatus(t *testing.T) {
	t.Parallel()

	gs := secretRefGitServer(codebaseApi.GitProviderGithub)
	cl := newGitServerClient(t, gs, gitSecret(map[string]string{"token": "t", "username": "u"}))

	got := reconcileGitServer(t, cl, gs)
	require.Contains(t, got.Status.Error, "secretString")

	secret := &corev1.Secret{}
	require.NoError(t, cl.Get(context.Background(), client.ObjectKey{Namespace: "namespace", Name: "git-secret"}, secret))

	secret.Data[util.GitServerSecretWebhookSecretField] = []byte("s")
	require.NoError(t, cl.Update(context.Background(), secret))

	got = reconcileGitServer(t, cl, gs)

	assert.Empty(t, got.Status.Error)
	assert.True(t, got.Status.IsSuccess())
	assert.True(t, got.Status.Connected)
}

func TestReconcileGitServer_Reconcile_DoesNotWriteSecret(t *testing.T) {
	t.Parallel()

	controllerOwner := func(apiVersion, kind, name string) []metaV1.OwnerReference {
		controller := true

		return []metaV1.OwnerReference{{
			APIVersion: apiVersion,
			Kind:       kind,
			Name:       name,
			UID:        "owner-uid",
			Controller: &controller,
		}}
	}

	owners := map[string][]metaV1.OwnerReference{
		"no owner":       nil,
		"ExternalSecret": controllerOwner("external-secrets.io/v1", "ExternalSecret", "git-secret"),
		"GitServer":      controllerOwner("v2.edp.epam.com/v1", "GitServer", "git-server"),
	}

	for _, provider := range []string{
		codebaseApi.GitProviderGithub,
		codebaseApi.GitProviderGitlab,
		codebaseApi.GitProviderGerrit,
		codebaseApi.GitProviderBitbucket,
	} {
		for form, gs := range map[string]*codebaseApi.GitServer{
			"secretRef": secretRefGitServer(provider),
			"legacy":    legacyGitServer(provider),
		} {
			for owner, references := range owners {
				t.Run(provider+": "+form+", "+owner, func(t *testing.T) {
					t.Parallel()

					gs := gs.DeepCopy()
					secret := gitSecret(map[string]string{"token": "t", "username": "u", "secretString": "s"})
					secret.OwnerReferences = references
					cl := newGitServerClient(t, gs, secret)

					want := &corev1.Secret{}
					require.NoError(t, cl.Get(context.Background(), client.ObjectKeyFromObject(secret), want))

					got := reconcileGitServer(t, cl, gs)
					require.Equal(t, form == "secretRef", got.Status.Connected)

					gotSecret := &corev1.Secret{}
					require.NoError(t, cl.Get(context.Background(), client.ObjectKeyFromObject(secret), gotSecret))
					assert.Equal(t, want, gotSecret)
				})
			}
		}
	}
}
