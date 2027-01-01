package codebasebranch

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
	"github.com/epam/edp-codebase-operator/v2/pkg/model"
	"github.com/epam/edp-codebase-operator/v2/pkg/platform"
	codebasepredicate "github.com/epam/edp-codebase-operator/v2/pkg/predicate"
	"github.com/epam/edp-codebase-operator/v2/pkg/testutils"
	"github.com/epam/edp-codebase-operator/v2/pkg/util"
)

func TestReconcileCodebaseBranch_GitServerChangeStartsReconcile(t *testing.T) {
	const (
		namespace    = "default"
		eventTimeout = 30 * time.Second
		tick         = 50 * time.Millisecond
	)

	ctx := context.Background()

	scheme := runtime.NewScheme()
	require.NoError(t, corev1.AddToScheme(scheme))
	require.NoError(t, codebaseApi.AddToScheme(scheme))

	cl, start := testutils.StartEnvTest(t, scheme, namespace, testutils.GetWebhookCRDDirectoryPaths(),
		func(mgr ctrl.Manager) error {
			return NewReconcileCodebaseBranch(mgr.GetClient(), mgr.GetScheme(), logr.Discard()).SetupWithManager(mgr, 1)
		})

	require.NoError(t, cl.Create(ctx, &corev1.ConfigMap{
		ObjectMeta: metaV1.ObjectMeta{Name: platform.KrciConfigMap, Namespace: namespace},
		Data: map[string]string{
			platform.KrciConfigContainerRegistryHost:  "registry.example.com",
			platform.KrciConfigContainerRegistrySpace: "krci",
		},
	}))

	newGitServer := func(name string) *codebaseApi.GitServer {
		return &codebaseApi.GitServer{
			ObjectMeta: metaV1.ObjectMeta{Name: name, Namespace: namespace},
			Spec: codebaseApi.GitServerSpec{
				GitProvider: codebaseApi.GitProviderGitlab,
				URL:         "https://gitlab.example.com",
				SecretRef:   &codebaseApi.GitServerSecretRef{Name: "gitlab-secret"},
			},
		}
	}
	// The branch exists in Git: its reconcile sends no request to the Git host.
	createBranch := func(name, gitServer string) *codebaseApi.CodebaseBranch {
		t.Helper()

		codebase := &codebaseApi.Codebase{
			ObjectMeta: metaV1.ObjectMeta{Name: name, Namespace: namespace},
			Spec: codebaseApi.CodebaseSpec{
				Lang:          "go",
				Framework:     "gin",
				BuildTool:     "go",
				Type:          util.Application,
				Strategy:      codebaseApi.Import,
				GitServer:     gitServer,
				GitUrlPath:    "/group/" + name,
				DefaultBranch: "main",
				CiTool:        util.CITekton,
				Versioning:    codebaseApi.Versioning{Type: codebaseApi.VersioningTypDefault},
			},
		}
		require.NoError(t, cl.Create(ctx, codebase))

		branch := &codebaseApi.CodebaseBranch{
			ObjectMeta: metaV1.ObjectMeta{Name: name + "-main", Namespace: namespace},
			Spec: codebaseApi.CodebaseBranchSpec{
				CodebaseName: name,
				BranchName:   "main",
				Pipelines:    map[string]string{"review": "review", "build": "build"},
			},
		}
		require.NoError(t, cl.Create(ctx, branch))

		branch.Status = codebaseApi.CodebaseBranchStatus{
			Status:          util.StatusFailed,
			Action:          codebaseApi.PutGitBranch,
			Result:          codebaseApi.Error,
			Value:           "failed",
			LastTimeUpdated: metaV1.Now(),
			Git:             codebaseApi.CodebaseBranchGitStatusBranchCreated,
		}
		require.NoError(t, cl.Status().Update(ctx, branch))

		return branch
	}
	eventuallyFinished := func(branch *codebaseApi.CodebaseBranch) {
		t.Helper()

		require.Eventually(t, func() bool {
			return cl.Get(ctx, client.ObjectKeyFromObject(branch), branch) == nil &&
				branch.Status.Status == model.StatusFinished
		}, eventTimeout, tick)
	}
	// A status update of a CodebaseBranch starts no reconcile, and no retry is scheduled after a success.
	setFailed := func(cached client.Reader, branch *codebaseApi.CodebaseBranch) {
		t.Helper()

		testutils.WaitForIdle(t, cl, branch)

		branch.Status.Status = util.StatusFailed
		require.NoError(t, cl.Status().Update(ctx, branch))
		testutils.WaitForCache(t, cl, cached, branch)
	}

	gitServer := newGitServer("gitlab")
	require.NoError(t, cl.Create(ctx, gitServer))

	onGitServer := createBranch("on-gitlab", gitServer.Name)
	onAbsent := createBranch("on-absent", "absent")

	cached := start()

	eventuallyFinished(onGitServer)
	eventuallyFinished(onAbsent)

	setFailed(cached, onGitServer)

	patch := client.RawPatch(types.MergePatchType, []byte(`{"spec":{"url":"https://gitlab.example.com:8443"}}`))
	require.NoError(t, cl.Patch(ctx, gitServer, patch))
	eventuallyFinished(onGitServer)

	setFailed(cached, onAbsent)
	require.NoError(t, cl.Create(ctx, newGitServer("absent")))
	eventuallyFinished(onAbsent)
}

func TestReconcileCodebaseBranch_unfinishedBranches(t *testing.T) {
	scheme := runtime.NewScheme()
	require.NoError(t, codebaseApi.AddToScheme(scheme))

	codebase := func(name, gitServer string) *codebaseApi.Codebase {
		return &codebaseApi.Codebase{
			ObjectMeta: metaV1.ObjectMeta{Name: name, Namespace: "ns"},
			Spec:       codebaseApi.CodebaseSpec{GitServer: gitServer},
		}
	}
	branch := func(namespace, name, codebaseName, status string) *codebaseApi.CodebaseBranch {
		return &codebaseApi.CodebaseBranch{
			ObjectMeta: metaV1.ObjectMeta{Name: name, Namespace: namespace},
			Spec:       codebaseApi.CodebaseBranchSpec{CodebaseName: codebaseName},
			Status:     codebaseApi.CodebaseBranchStatus{Status: status},
		}
	}
	paused := branch("ns", "paused", "app", util.StatusFailed)
	paused.Annotations = map[string]string{"edp.epam.com/paused": "true"}

	gitServer := &codebaseApi.GitServer{ObjectMeta: metaV1.ObjectMeta{Name: "gitlab", Namespace: "ns"}}
	pause := codebasepredicate.NewPause(logr.Discard())

	cl := fake.NewClientBuilder().WithScheme(scheme).WithObjects(
		codebase("app", "gitlab"),
		codebase("other-app", "github"),
		branch("ns", "failed", "app", util.StatusFailed),
		branch("ns", "new", "app", ""),
		branch("ns", "finished", "app", model.StatusFinished),
		branch("ns", "other-git-server", "other-app", util.StatusFailed),
		branch("other-ns", "other-namespace", "app", util.StatusFailed),
		paused,
	).Build()

	got := NewReconcileCodebaseBranch(cl, scheme, logr.Discard()).
		unfinishedBranches(context.Background(), gitServer, pause)
	assert.ElementsMatch(t, []reconcile.Request{
		{NamespacedName: types.NamespacedName{Namespace: "ns", Name: "failed"}},
		{NamespacedName: types.NamespacedName{Namespace: "ns", Name: "new"}},
	}, got)

	noScheme := fake.NewClientBuilder().WithScheme(runtime.NewScheme()).Build()
	assert.Empty(t, NewReconcileCodebaseBranch(noScheme, scheme, logr.Discard()).
		unfinishedBranches(context.Background(), gitServer, pause))
}
