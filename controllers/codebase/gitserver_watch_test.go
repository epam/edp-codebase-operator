package codebase

import (
	"context"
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
	codebasepredicate "github.com/epam/edp-codebase-operator/v2/pkg/predicate"
	"github.com/epam/edp-codebase-operator/v2/pkg/testutils"
	"github.com/epam/edp-codebase-operator/v2/pkg/util"
)

func TestReconcileCodebase_GitServerChangeStartsReconcile(t *testing.T) {
	const (
		namespace    = "default"
		eventTimeout = 30 * time.Second
		tick         = 50 * time.Millisecond
		// The delay after this number of failures is longer than one year.
		failureCount = 15
	)

	t.Setenv(util.WorkDirEnv, t.TempDir())

	ctx := context.Background()

	scheme := runtime.NewScheme()
	require.NoError(t, corev1.AddToScheme(scheme))
	require.NoError(t, codebaseApi.AddToScheme(scheme))

	cl, start := testutils.StartEnvTest(t, scheme, namespace, testutils.GetWebhookCRDDirectoryPaths(),
		func(mgr ctrl.Manager) error {
			return NewReconcileCodebase(mgr.GetClient(), mgr.GetScheme(), logr.Discard()).SetupWithManager(mgr)
		})

	newGitServer := func(name string) *codebaseApi.GitServer {
		return &codebaseApi.GitServer{
			ObjectMeta: metaV1.ObjectMeta{Name: name, Namespace: namespace},
			Spec: codebaseApi.GitServerSpec{
				GitProvider:      codebaseApi.GitProviderGitlab,
				URL:              "https://gitlab.example.com",
				NameSshKeySecret: "gitlab-secret",
			},
		}
	}
	// Each step of the chain that calls the Git host is done or off.
	createProvisioned := func(name, gitServer string) *codebaseApi.Codebase {
		t.Helper()

		codebase := &codebaseApi.Codebase{
			ObjectMeta: metaV1.ObjectMeta{Name: name, Namespace: namespace},
			Spec: codebaseApi.CodebaseSpec{
				Lang:                      "go",
				Framework:                 "gin",
				BuildTool:                 "go",
				Type:                      util.Application,
				Strategy:                  codebaseApi.Import,
				GitServer:                 gitServer,
				GitUrlPath:                "/group/" + name,
				DefaultBranch:             "main",
				CiTool:                    util.CIGitLab,
				DisablePutDeployTemplates: true,
				Versioning:                codebaseApi.Versioning{Type: codebaseApi.VersioningTypDefault},
			},
		}
		require.NoError(t, cl.Create(ctx, codebase))

		codebase.Status = codebaseApi.CodebaseStatus{
			Status:          util.StatusFailed,
			Action:          codebaseApi.PutGitWebRepoUrl,
			Result:          codebaseApi.Error,
			Value:           "failed",
			LastTimeUpdated: metaV1.Now(),
			Git:             util.ProjectTemplatesPushedStatus,
			FailureCount:    failureCount,
		}
		require.NoError(t, cl.Status().Update(ctx, codebase))

		return codebase
	}
	eventually := func(codebase *codebaseApi.Codebase, condition func(status *codebaseApi.CodebaseStatus) bool) {
		t.Helper()

		require.Eventually(t, func() bool {
			got := &codebaseApi.Codebase{}

			return cl.Get(ctx, client.ObjectKeyFromObject(codebase), got) == nil && condition(&got.Status)
		}, eventTimeout, tick)
	}
	failedAgain := func(status *codebaseApi.CodebaseStatus) bool {
		return status.FailureCount > failureCount && !status.Available
	}
	available := func(status *codebaseApi.CodebaseStatus) bool { return status.Available }

	legacy := newGitServer("legacy")
	require.NoError(t, cl.Create(ctx, legacy))

	onLegacy := createProvisioned("on-legacy", legacy.Name)
	onAbsent := createProvisioned("on-absent", "absent")

	cached := start()

	eventually(onLegacy, failedAgain)
	eventually(onAbsent, failedAgain)
	testutils.WaitForCache(t, cl, cached, onLegacy)
	testutils.WaitForCache(t, cl, cached, onAbsent)

	patch := client.RawPatch(types.MergePatchType, []byte(`{"spec":{"secretRef":{"name":"gitlab-secret"}}}`))
	require.NoError(t, cl.Patch(ctx, legacy, patch))
	eventually(onLegacy, available)

	absent := newGitServer("absent")
	absent.Spec.SecretRef = &codebaseApi.GitServerSecretRef{Name: "gitlab-secret"}
	require.NoError(t, cl.Create(ctx, absent))
	eventually(onAbsent, available)

	// A status update of a Codebase starts no reconcile: only the GitServer can start this one.
	testutils.WaitForIdle(t, cl, onLegacy)

	onLegacy.Status.Available = false
	require.NoError(t, cl.Status().Update(ctx, onLegacy))
	testutils.WaitForCache(t, cl, cached, onLegacy)
	require.NoError(t, cl.Get(ctx, client.ObjectKeyFromObject(legacy), legacy))

	legacy.Status.Connected = true
	legacy.Status.SetSuccess()
	require.NoError(t, cl.Status().Update(ctx, legacy))
	eventually(onLegacy, available)
}

func TestReconcileCodebase_unavailableCodebases(t *testing.T) {
	scheme := runtime.NewScheme()
	require.NoError(t, codebaseApi.AddToScheme(scheme))

	codebase := func(namespace, name, gitServer string, available bool) *codebaseApi.Codebase {
		return &codebaseApi.Codebase{
			ObjectMeta: metaV1.ObjectMeta{Name: name, Namespace: namespace},
			Spec:       codebaseApi.CodebaseSpec{GitServer: gitServer},
			Status:     codebaseApi.CodebaseStatus{Available: available},
		}
	}
	paused := codebase("ns", "paused", "gitlab", false)
	paused.Annotations = map[string]string{"edp.epam.com/paused": "true"}

	gitServer := &codebaseApi.GitServer{ObjectMeta: metaV1.ObjectMeta{Name: "gitlab", Namespace: "ns"}}
	pause := codebasepredicate.NewPause(logr.Discard())

	cl := fake.NewClientBuilder().WithScheme(scheme).WithObjects(
		codebase("ns", "failed", "gitlab", false),
		codebase("ns", "available", "gitlab", true),
		codebase("ns", "other-git-server", "github", false),
		codebase("other-ns", "other-namespace", "gitlab", false),
		paused,
	).Build()

	got := NewReconcileCodebase(cl, scheme, logr.Discard()).unavailableCodebases(context.Background(), gitServer, pause)
	assert.Equal(t, []reconcile.Request{{NamespacedName: types.NamespacedName{Namespace: "ns", Name: "failed"}}}, got)

	noScheme := fake.NewClientBuilder().WithScheme(runtime.NewScheme()).Build()
	assert.Empty(t,
		NewReconcileCodebase(noScheme, scheme, logr.Discard()).unavailableCodebases(context.Background(), gitServer, pause))
}
