package gitserver

import (
	"context"
	"errors"
	"net/http"
	"strings"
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
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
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
			GitHost:          "g-host",
			NameSshKeySecret: "ssh-secret",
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
	assert.Contains(t, loggerSink.LastError().Error(), "failed to get GitServer secret ssh-secret")
}

func TestReconcileGitServer_UpdateStatus_ShouldPassWithSuccess(t *testing.T) {
	gs := &codebaseApi.GitServer{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "NewMockGitServer",
			Namespace: "namespace",
		},
		Spec: codebaseApi.GitServerSpec{
			GitHost:          "g-host",
			NameSshKeySecret: "ssh-secret",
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
			GitHost:          "g-host",
			NameSshKeySecret: "ssh-secret",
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

const testKey = `-----BEGIN OPENSSH PRIVATE KEY-----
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
-----END OPENSSH PRIVATE KEY-----`

func TestReconcileGitServer_ServerUnavailable(t *testing.T) {
	gs := &codebaseApi.GitServer{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "NewMockGitServer",
			Namespace: "namespace",
		},
		Spec: codebaseApi.GitServerSpec{
			GitHost:          "g-host",
			NameSshKeySecret: "ssh-secret",
		},
	}
	scheme := runtime.NewScheme()
	require.NoError(t, codebaseApi.AddToScheme(scheme))
	require.NoError(t, corev1.AddToScheme(scheme))

	secret := corev1.Secret{
		ObjectMeta: metaV1.ObjectMeta{Name: "ssh-secret", Namespace: gs.Namespace},
		Data: map[string][]byte{
			util.PrivateSShKeyName:                 []byte(testKey),
			util.GitServerSecretTokenField:         []byte("tkn"),
			util.GitServerSecretWebhookSecretField: []byte("hook-secret"),
		}}

	fakeCl := fake.NewClientBuilder().
		WithScheme(scheme).
		WithRuntimeObjects(gs, &secret).
		WithStatusSubresource(gs).
		Build()

	logger := platform.NewLoggerMock()
	loggerSink, ok := logger.GetSink().(*platform.LoggerMock)
	require.True(t, ok)

	r := ReconcileGitServer{
		client: fakeCl,
	}

	req := reconcile.Request{
		NamespacedName: types.NamespacedName{
			Name:      gs.Name,
			Namespace: gs.Namespace,
		},
	}

	res, err := r.Reconcile(ctrl.LoggerInto(context.Background(), logger), req)
	assert.NoError(t, err)
	assert.Equal(t, res.RequeueAfter, defaultRequeueTime)
	require.Error(t, loggerSink.LastError())
	assert.Contains(t, loggerSink.LastError().Error(), "failed to establish connection to Git Server")

	testedGitServer := &codebaseApi.GitServer{}
	require.NoError(t, fakeCl.Get(context.Background(), req.NamespacedName, testedGitServer))
	assert.Equal(t, "failed", testedGitServer.Status.Status)
}

func TestReconcileGitServer_InvalidSSHKey(t *testing.T) {
	scheme := runtime.NewScheme()
	err := corev1.AddToScheme(scheme)
	require.NoError(t, err)

	err = codebaseApi.AddToScheme(scheme)
	require.NoError(t, err)

	gs := &codebaseApi.GitServer{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "NewMockGitServer",
			Namespace: "namespace",
		},
		Spec: codebaseApi.GitServerSpec{
			GitHost:          "g-host",
			NameSshKeySecret: "ssh-secret",
		},
	}

	secret := &corev1.Secret{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "ssh-secret",
			Namespace: gs.Namespace,
		},
		Data: map[string][]byte{
			util.PrivateSShKeyName:                 []byte("invalid-ssh-key"),
			util.GitServerSecretTokenField:         []byte("tkn"),
			util.GitServerSecretWebhookSecretField: []byte("hook-secret"),
		},
	}

	fakeCl := fake.NewClientBuilder().
		WithScheme(scheme).
		WithRuntimeObjects(gs, secret).
		WithStatusSubresource(gs).
		Build()

	r := ReconcileGitServer{
		client: fakeCl,
	}

	req := reconcile.Request{
		NamespacedName: types.NamespacedName{
			Name:      gs.Name,
			Namespace: gs.Namespace,
		},
	}

	logger := platform.NewLoggerMock()
	loggerSink, ok := logger.GetSink().(*platform.LoggerMock)
	require.True(t, ok)

	_, err = r.Reconcile(ctrl.LoggerInto(context.Background(), logger), req)
	require.NoError(t, err)
	require.Error(t, loggerSink.LastError())
	require.Contains(t, loggerSink.LastError().Error(), "failed to parse private key")

	gotGitServer := &codebaseApi.GitServer{}
	err = fakeCl.Get(context.Background(), req.NamespacedName, gotGitServer)
	require.NoError(t, err)
	assert.False(t, gotGitServer.Status.Connected)
}

func TestReconcileGitServer_SecretRefWithoutSSHFields(t *testing.T) {
	scheme := runtime.NewScheme()
	require.NoError(t, corev1.AddToScheme(scheme))
	require.NoError(t, codebaseApi.AddToScheme(scheme))

	gs := &codebaseApi.GitServer{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "gitlab",
			Namespace: "namespace",
		},
		Spec: codebaseApi.GitServerSpec{
			GitHost:     "git.example.com",
			GitProvider: codebaseApi.GitProviderGitlab,
			HttpsPort:   443,
			SecretRef:   &codebaseApi.GitServerSecretRef{Name: "gitlab-secret"},
			WebhookUrl:  "https://test-webhook-url",
		},
	}

	// id_rsa is not a valid key: an SSH connection check would fail the GitServer.
	secret := &corev1.Secret{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "gitlab-secret",
			Namespace: gs.Namespace,
		},
		Data: map[string][]byte{
			util.GitServerSecretTokenField:         []byte("tkn"),
			util.GitServerSecretUserNameField:      []byte("bot"),
			util.GitServerSecretWebhookSecretField: []byte("hook-secret"),
			util.PrivateSShKeyName:                 []byte("not-a-key"),
		},
	}

	fakeCl := fake.NewClientBuilder().
		WithScheme(scheme).
		WithRuntimeObjects(gs, secret).
		WithStatusSubresource(gs).
		Build()

	r := ReconcileGitServer{client: fakeCl, transport: testutils.NewHTTPSTransport(t, answerProviderCall)}
	req := reconcile.Request{NamespacedName: types.NamespacedName{Name: gs.Name, Namespace: gs.Namespace}}

	_, err := r.Reconcile(ctrl.LoggerInto(context.Background(), platform.NewLoggerMock()), req)
	require.NoError(t, err)

	gotGitServer := &codebaseApi.GitServer{}
	require.NoError(t, fakeCl.Get(context.Background(), req.NamespacedName, gotGitServer))
	assert.True(t, gotGitServer.Status.Connected)
	assert.True(t, gotGitServer.Status.IsSuccess())
	assert.Empty(t, gotGitServer.Status.Error)

	gotSecret := &corev1.Secret{}
	require.NoError(t, fakeCl.Get(context.Background(), types.NamespacedName{
		Name: secret.Name, Namespace: secret.Namespace,
	}, gotSecret))
	assert.Empty(t, gotSecret.OwnerReferences)
}

func TestReconcileGitServer_EnsureSecretOwnership(t *testing.T) {
	t.Parallel()

	const (
		ns         = "namespace"
		targetName = "git-server"
	)

	gitServer := func(name, secretName string) *codebaseApi.GitServer {
		return &codebaseApi.GitServer{
			ObjectMeta: metaV1.ObjectMeta{Name: name, Namespace: ns, UID: types.UID(name + "-uid")},
			Spec:       codebaseApi.GitServerSpec{GitHost: "g-host", NameSshKeySecret: secretName},
		}
	}
	secret := func(name string, owners ...metaV1.OwnerReference) *corev1.Secret {
		return &corev1.Secret{ObjectMeta: metaV1.ObjectMeta{Name: name, Namespace: ns, OwnerReferences: owners}}
	}
	gsOwner := func(name string) metaV1.OwnerReference {
		controller := true

		return metaV1.OwnerReference{
			APIVersion: codebaseApi.GroupVersion.String(),
			Kind:       "GitServer",
			Name:       name,
			UID:        types.UID(name + "-uid"),
			Controller: &controller,
		}
	}
	extOwner := func() metaV1.OwnerReference {
		controller := true

		return metaV1.OwnerReference{
			APIVersion: "external-secrets.io/v1beta1",
			Kind:       "ExternalSecret",
			Name:       "ssh-secret",
			UID:        "external-secret-uid",
			Controller: &controller,
		}
	}

	tests := []struct {
		name      string
		secretRef string
		// objects returns the fresh fixtures for the subtest, including the target GitServer.
		objects     func() []client.Object
		interceptor interceptor.Funcs
		wantErr     bool
		verify      func(t *testing.T, secret *corev1.Secret, getErr error)
	}{
		{
			name:      "adopts an unowned secret",
			secretRef: "ssh-secret",
			objects: func() []client.Object {
				return []client.Object{gitServer(targetName, "ssh-secret"), secret("ssh-secret")}
			},
			verify: func(t *testing.T, s *corev1.Secret, getErr error) {
				require.NoError(t, getErr)
				require.Len(t, s.OwnerReferences, 1)
				assert.Equal(t, "GitServer", s.OwnerReferences[0].Kind)
				assert.Equal(t, targetName, s.OwnerReferences[0].Name)
				require.NotNil(t, s.OwnerReferences[0].Controller)
				assert.True(t, *s.OwnerReferences[0].Controller)
			},
		},
		{
			name:      "leaves a secret controlled by another resource untouched",
			secretRef: "ssh-secret",
			objects: func() []client.Object {
				return []client.Object{gitServer(targetName, "ssh-secret"), secret("ssh-secret", extOwner())}
			},
			verify: func(t *testing.T, s *corev1.Secret, getErr error) {
				require.NoError(t, getErr)
				require.Len(t, s.OwnerReferences, 1)
				assert.Equal(t, "ExternalSecret", s.OwnerReferences[0].Kind)
			},
		},
		{
			name:      "is idempotent when already owned by this GitServer",
			secretRef: "ssh-secret",
			objects: func() []client.Object {
				return []client.Object{gitServer(targetName, "ssh-secret"), secret("ssh-secret", gsOwner(targetName))}
			},
			verify: func(t *testing.T, s *corev1.Secret, getErr error) {
				require.NoError(t, getErr)
				require.Len(t, s.OwnerReferences, 1)
				assert.Equal(t, targetName, s.OwnerReferences[0].Name)
			},
		},
		{
			name:      "treats a not-yet-provisioned secret as a no-op",
			secretRef: "missing-secret",
			objects:   func() []client.Object { return []client.Object{gitServer(targetName, "missing-secret")} },
			verify: func(t *testing.T, _ *corev1.Secret, getErr error) {
				require.Error(t, getErr) // the secret was never created
			},
		},
		{
			name:      "does not exclusively own a secret shared by multiple GitServers",
			secretRef: "ssh-secret",
			objects: func() []client.Object {
				return []client.Object{
					gitServer(targetName, "ssh-secret"),
					gitServer("other-git-server", "ssh-secret"),
					secret("ssh-secret"),
				}
			},
			verify: func(t *testing.T, s *corev1.Secret, getErr error) {
				require.NoError(t, getErr)
				assert.Empty(t, s.OwnerReferences)
			},
		},
		{
			name:      "returns an error when reading the secret fails",
			secretRef: "ssh-secret",
			objects: func() []client.Object {
				return []client.Object{gitServer(targetName, "ssh-secret"), secret("ssh-secret")}
			},
			interceptor: interceptor.Funcs{
				Get: func(
					_ context.Context,
					_ client.WithWatch,
					_ client.ObjectKey,
					obj client.Object,
					_ ...client.GetOption,
				) error {
					if _, ok := obj.(*corev1.Secret); ok {
						return errors.New("get failed")
					}

					return nil
				},
			},
			wantErr: true,
		},
		{
			name:      "returns an error when listing GitServers fails",
			secretRef: "ssh-secret",
			objects: func() []client.Object {
				return []client.Object{gitServer(targetName, "ssh-secret"), secret("ssh-secret")}
			},
			interceptor: interceptor.Funcs{
				List: func(_ context.Context, _ client.WithWatch, _ client.ObjectList, _ ...client.ListOption) error {
					return errors.New("list failed")
				},
			},
			wantErr: true,
		},
		{
			name:      "returns an error when updating the secret fails",
			secretRef: "ssh-secret",
			objects: func() []client.Object {
				return []client.Object{gitServer(targetName, "ssh-secret"), secret("ssh-secret")}
			},
			interceptor: interceptor.Funcs{
				Update: func(_ context.Context, _ client.WithWatch, _ client.Object, _ ...client.UpdateOption) error {
					return errors.New("update failed")
				},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			scheme := runtime.NewScheme()
			require.NoError(t, corev1.AddToScheme(scheme))
			require.NoError(t, codebaseApi.AddToScheme(scheme))

			objects := tt.objects()
			target := objects[0].(*codebaseApi.GitServer)

			fakeCl := fake.NewClientBuilder().
				WithScheme(scheme).
				WithObjects(objects...).
				WithInterceptorFuncs(tt.interceptor).
				Build()
			r := ReconcileGitServer{client: fakeCl}

			err := r.ensureSecretOwnership(context.Background(), target)

			if tt.wantErr {
				require.Error(t, err)
				return
			}

			require.NoError(t, err)

			gotSecret := &corev1.Secret{}
			getErr := fakeCl.Get(context.Background(), types.NamespacedName{Name: tt.secretRef, Namespace: ns}, gotSecret)
			tt.verify(t, gotSecret, getErr)
		})
	}
}

func TestReconcileGitServer_Reconcile_SecretOwnershipFailureSetsFailedStatus(t *testing.T) {
	t.Parallel()

	scheme := runtime.NewScheme()
	require.NoError(t, corev1.AddToScheme(scheme))
	require.NoError(t, codebaseApi.AddToScheme(scheme))

	gs := &codebaseApi.GitServer{
		ObjectMeta: metaV1.ObjectMeta{Name: "git-server", Namespace: "namespace"},
		Spec:       codebaseApi.GitServerSpec{GitHost: "g-host", NameSshKeySecret: "ssh-secret"},
		Status:     codebaseApi.GitServerStatus{Connected: true},
	}
	secret := &corev1.Secret{ObjectMeta: metaV1.ObjectMeta{Name: "ssh-secret", Namespace: gs.Namespace}}

	fakeCl := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(gs, secret).
		WithStatusSubresource(gs).
		WithInterceptorFuncs(interceptor.Funcs{
			List: func(_ context.Context, _ client.WithWatch, _ client.ObjectList, _ ...client.ListOption) error {
				return errors.New("list failed")
			},
		}).
		Build()

	r := ReconcileGitServer{client: fakeCl}

	res, err := r.Reconcile(ctrl.LoggerInto(context.Background(), logr.Discard()), reconcile.Request{
		NamespacedName: types.NamespacedName{Name: gs.Name, Namespace: gs.Namespace},
	})

	require.NoError(t, err)
	assert.Equal(t, defaultRequeueTime, res.RequeueAfter)

	gotGitServer := &codebaseApi.GitServer{}
	require.NoError(t, fakeCl.Get(
		context.Background(),
		types.NamespacedName{Name: gs.Name, Namespace: gs.Namespace},
		gotGitServer,
	))
	assert.Equal(t, "failed", gotGitServer.Status.Status)
	assert.False(t, gotGitServer.Status.Connected)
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
	gitHost := "git.example.com"
	if provider == codebaseApi.GitProviderBitbucket {
		gitHost = "bitbucket.org"
	}

	return &codebaseApi.GitServer{
		ObjectMeta: metaV1.ObjectMeta{Name: "git-server", Namespace: "namespace"},
		Spec: codebaseApi.GitServerSpec{
			GitHost:     gitHost,
			GitProvider: provider,
			HttpsPort:   443,
			SecretRef:   &codebaseApi.GitServerSecretRef{Name: "git-secret"},
			WebhookUrl:  "https://test-webhook-url",
		},
	}
}

func sshKeyGitServer(provider string) *codebaseApi.GitServer {
	gs := secretRefGitServer(provider)
	gs.Spec.SecretRef = nil
	gs.Spec.NameSshKeySecret = "git-secret"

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
		gitServer *codebaseApi.GitServer
		data      map[string]string
		wantError string
	}{
		{
			name:      "secretRef: all keys missing",
			gitServer: secretRefGitServer(codebaseApi.GitProviderGithub),
			data:      map[string]string{},
			wantError: "GitServer secret git-secret has no value for required keys: token, username, secretString",
		},
		{
			name:      "secretRef: empty username",
			gitServer: secretRefGitServer(codebaseApi.GitProviderGitlab),
			data:      map[string]string{"token": "t", "username": "", "secretString": "s"},
			wantError: "GitServer secret git-secret has no value for required keys: username",
		},
		{
			name:      "nameSshKeySecret: all keys missing, username not required",
			gitServer: sshKeyGitServer(codebaseApi.GitProviderGitlab),
			data:      map[string]string{},
			wantError: "GitServer secret git-secret has no value for required keys: token, secretString, id_rsa",
		},
		{
			name:      "nameSshKeySecret: empty id_rsa",
			gitServer: sshKeyGitServer(codebaseApi.GitProviderBitbucket),
			data:      map[string]string{"token": "t", "secretString": "s", "id_rsa": ""},
			wantError: "GitServer secret git-secret has no value for required keys: id_rsa",
		},
		{
			name:      "secretRef: gerrit, all keys missing",
			gitServer: secretRefGitServer(codebaseApi.GitProviderGerrit),
			data:      map[string]string{},
			wantError: "GitServer secret git-secret has no value for required keys: token, username, secretString",
		},
		{
			name:      "secretRef: gerrit, id_rsa set, no SSH connection",
			gitServer: secretRefGitServer(codebaseApi.GitProviderGerrit),
			data:      map[string]string{"token": "t", "username": "u", "secretString": "s", "id_rsa": testKey},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := reconcileGitServer(t, newGitServerClient(t, tt.gitServer, gitSecret(tt.data)), tt.gitServer)

			assert.Equal(t, tt.wantError, got.Status.Error)
			assert.Equal(t, tt.wantError == "", got.Status.IsSuccess())
			assert.Equal(t, tt.wantError == "", got.Status.Connected)
		})
	}
}

func TestReconcileGitServer_Reconcile_NoSecretRef(t *testing.T) {
	t.Parallel()

	const (
		github  = "GitServer has no secretRef: GitHub requires a GitHub App. "
		gerrit  = "GitServer has no secretRef: HTTPS is required for Gerrit. "
		action  = "Set spec.secretRef.name to the name of the GitServer secret.\n"
		command = "Run:\n" +
			`kubectl patch gitserver git-server -n namespace --type merge -p '{"spec":{"secretRef":{"name":"git-secret"}}}'` +
			"\n"
		keys       = "The secret must have the keys token, username and secretString. "
		githubKeys = "The secret must come from a GitHub App and have the keys token, username and secretString. "
		guide      = "See https://docs.kuberocketci.io/docs/operator-guide/upgrade/upgrade-krci-3.18"
	)

	tests := []struct {
		name             string
		provider         string
		nameSSHKeySecret string
		wantError        string
	}{
		{
			name:             "github: nameSshKeySecret",
			provider:         codebaseApi.GitProviderGithub,
			nameSSHKeySecret: "git-secret",
			wantError:        github + command + githubKeys + guide,
		},
		{
			name:             "gerrit: nameSshKeySecret",
			provider:         codebaseApi.GitProviderGerrit,
			nameSSHKeySecret: "git-secret",
			wantError:        gerrit + command + keys + guide,
		},
		{
			name:             "gerrit: nameSshKeySecret that is not safe in a shell command",
			provider:         codebaseApi.GitProviderGerrit,
			nameSSHKeySecret: `x'; kubectl delete ns default; '`,
			wantError:        gerrit + action + keys + guide,
		},
		{
			name:      "github: neither field",
			provider:  codebaseApi.GitProviderGithub,
			wantError: github + action + githubKeys + guide,
		},
		{
			name:      "gerrit: neither field",
			provider:  codebaseApi.GitProviderGerrit,
			wantError: gerrit + action + keys + guide,
		},
		{
			name:      "gitlab: neither field",
			provider:  codebaseApi.GitProviderGitlab,
			wantError: "GitServer has no secretRef. " + action + keys + guide,
		},
		{
			name:      "bitbucket: neither field",
			provider:  codebaseApi.GitProviderBitbucket,
			wantError: "GitServer has no secretRef. " + action + keys + "The key token must have the raw API token. " + guide,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			gs := secretRefGitServer(tt.provider)
			gs.Spec.SecretRef = nil
			gs.Spec.NameSshKeySecret = tt.nameSSHKeySecret

			got := reconcileGitServer(t, newGitServerClient(t, gs), gs)

			assert.Equal(t, "failed", got.Status.Status)
			assert.False(t, got.Status.Connected)
			assert.Equal(t, tt.wantError, got.Status.Error)
		})
	}
}

func TestReconcileGitServer_Reconcile_BothSecretFieldsUseSecretRef(t *testing.T) {
	t.Parallel()

	gs := secretRefGitServer(codebaseApi.GitProviderGithub)
	gs.Spec.NameSshKeySecret = "absent-secret"
	secret := gitSecret(map[string]string{"token": "t", "username": "u", "secretString": "s"})

	got := reconcileGitServer(t, newGitServerClient(t, gs, secret), gs)

	assert.Empty(t, got.Status.Error)
	assert.True(t, got.Status.Connected)
}

func TestReconcileGitServer_Reconcile_MissingSecret(t *testing.T) {
	t.Parallel()

	for _, gs := range []*codebaseApi.GitServer{
		secretRefGitServer(codebaseApi.GitProviderGitlab),
		sshKeyGitServer(codebaseApi.GitProviderGitlab),
	} {
		got := reconcileGitServer(t, newGitServerClient(t, gs), gs)

		assert.Equal(t, "failed", got.Status.Status)
		assert.Contains(t, got.Status.Error, "failed to get GitServer secret git-secret")
	}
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

func TestReconcileGitServer_Reconcile_WritesOnlyOwnerReference(t *testing.T) {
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
	externalSecretOwner := controllerOwner("external-secrets.io/v1", "ExternalSecret", "git-secret")
	gitServerOwner := controllerOwner("v2.edp.epam.com/v1", "GitServer", "git-server")

	secretRef := secretRefGitServer(codebaseApi.GitProviderGithub)
	legacy := sshKeyGitServer(codebaseApi.GitProviderGitlab)

	// The secret has no id_rsa: a legacy GitServer fails before the SSH connection.
	const legacyError = "GitServer secret git-secret has no value for required keys: id_rsa"

	tests := []struct {
		name      string
		gitServer *codebaseApi.GitServer
		owners    []metaV1.OwnerReference
		wantKinds []string
		wantError string
	}{
		{
			name:      "refused github: secret without an owner",
			gitServer: sshKeyGitServer(codebaseApi.GitProviderGithub),
			wantError: "GitServer has no secretRef: GitHub requires a GitHub App",
		},
		{
			name:      "refused gerrit: secret without an owner",
			gitServer: sshKeyGitServer(codebaseApi.GitProviderGerrit),
			wantError: "GitServer has no secretRef: HTTPS is required for Gerrit",
		},
		{
			name:      "nameSshKeySecret: secret without an owner",
			gitServer: legacy,
			wantKinds: []string{"GitServer"},
			wantError: legacyError,
		},
		{
			name:      "nameSshKeySecret: secret of an ExternalSecret",
			gitServer: legacy,
			owners:    externalSecretOwner,
			wantKinds: []string{"ExternalSecret"},
			wantError: legacyError,
		},
		{name: "secretRef: secret without an owner", gitServer: secretRef},
		{
			name:      "secretRef: secret of an ExternalSecret",
			gitServer: secretRef,
			owners:    externalSecretOwner,
			wantKinds: []string{"ExternalSecret"},
		},
		{
			name:      "secretRef: existing GitServer owner stays",
			gitServer: secretRef,
			owners:    gitServerOwner,
			wantKinds: []string{"GitServer"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			gs := tt.gitServer.DeepCopy()
			secret := gitSecret(map[string]string{"token": "t", "username": "u", "secretString": "s"})
			secret.OwnerReferences = tt.owners
			want := secret.DeepCopy().Data
			cl := newGitServerClient(t, gs, secret)

			got := reconcileGitServer(t, cl, gs)
			if tt.wantError == "" {
				require.Empty(t, got.Status.Error)
			} else {
				require.Contains(t, got.Status.Error, tt.wantError)
			}

			gotSecret := &corev1.Secret{}
			require.NoError(t, cl.Get(context.Background(), client.ObjectKeyFromObject(secret), gotSecret))
			assert.Equal(t, want, gotSecret.Data)

			kinds := make([]string, 0, len(gotSecret.OwnerReferences))
			for _, owner := range gotSecret.OwnerReferences {
				kinds = append(kinds, owner.Kind)
			}

			assert.ElementsMatch(t, tt.wantKinds, kinds)
		})
	}
}
