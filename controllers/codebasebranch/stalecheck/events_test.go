package stalecheck

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	eventsv1 "k8s.io/api/events/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/yaml"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	"github.com/epam/edp-codebase-operator/v2/pkg/testutils"
	"github.com/epam/edp-codebase-operator/v2/pkg/util"
)

// The recorder drops an event that the API server refuses, and the actions report no error.
func TestActions_APIServerAcceptsEventsWithOperatorRole(t *testing.T) {
	const operatorUser = "codebase-operator"

	ctx := context.Background()

	scheme := newScheme(t)
	require.NoError(t, clientgoscheme.AddToScheme(scheme))

	testEnv := &envtest.Environment{
		// The variable USE_EXISTING_CLUSTER must not select a real cluster: the test installs the CRDs.
		UseExistingCluster:    ptr.To(false),
		CRDDirectoryPaths:     testutils.GetCRDDirectoryPaths(),
		ErrorIfCRDPathMissing: true,
	}

	cfg, err := testEnv.Start()
	require.NoError(t, err)

	t.Cleanup(func() { assert.NoError(t, testEnv.Stop()) })

	k8sClient, err := client.New(cfg, client.Options{Scheme: scheme})
	require.NoError(t, err)

	chart, err := os.ReadFile(filepath.Join("..", "..", "..", "deploy-templates", "templates", "role.yaml"))
	require.NoError(t, err)

	// The rules before the first template action are plain YAML and apply to each platform.
	_, rules, found := strings.Cut(string(chart), "\nrules:")
	require.True(t, found)

	rules, _, _ = strings.Cut(rules, "\n{{")

	role := &rbacv1.Role{ObjectMeta: metav1.ObjectMeta{Name: operatorUser, Namespace: testNamespace}}
	require.NoError(t, yaml.Unmarshal([]byte("rules:"+rules), role))
	require.NoError(t, k8sClient.Create(ctx, role))
	require.NoError(t, k8sClient.Create(ctx, &rbacv1.RoleBinding{
		ObjectMeta: metav1.ObjectMeta{Name: role.Name, Namespace: testNamespace},
		RoleRef:    rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "Role", Name: role.Name},
		Subjects:   []rbacv1.Subject{{APIGroup: rbacv1.GroupName, Kind: rbacv1.UserKind, Name: operatorUser}},
	}))

	operator, err := testEnv.AddUser(envtest.User{Name: operatorUser}, nil)
	require.NoError(t, err)

	mgr, err := ctrl.NewManager(operator.Config(), ctrl.Options{
		Scheme:  scheme,
		Metrics: metricsserver.Options{BindAddress: "0"},
	})
	require.NoError(t, err)

	mgrCtx, stop := context.WithCancel(ctx)
	stopped := make(chan error, 1)

	go func() { stopped <- mgr.Start(mgrCtx) }()

	t.Cleanup(func() {
		stop()
		assert.NoError(t, <-stopped)
	})

	branch := newBranch("app-feature", "feature", "")
	require.NoError(t, k8sClient.Create(ctx, branch))

	branch.Status = codebaseApi.CodebaseBranchStatus{
		Status:          util.StatusFinished,
		Action:          codebaseApi.PutGitBranch,
		Result:          codebaseApi.Success,
		Value:           "active",
		LastTimeUpdated: metav1.Now(),
	}
	require.NoError(t, k8sClient.Status().Update(ctx, branch))

	recorder := mgr.GetEventRecorder("stale-branch-checker")
	mark := NewMarkAction(k8sClient, recorder)

	require.NoError(t, mark.Apply(ctx, branch, Verdict{RetainedBy: strings.Repeat("é", maxEventNoteLength)}))
	require.NoError(t, mark.Apply(ctx, branch, Verdict{ExistsInGit: true}))
	require.NoError(t, mark.Apply(ctx, branch, Verdict{}))
	require.NoError(t, NewCleanupAction(k8sClient, recorder, mark).Apply(ctx, branch, Verdict{}))

	require.EventuallyWithT(t, func(c *assert.CollectT) {
		list := &eventsv1.EventList{}
		require.NoError(c, k8sClient.List(ctx, list, client.InNamespace(testNamespace)))

		notes := map[string]string{}

		for i := range list.Items {
			notes[list.Items[i].Reason] = list.Items[i].Note
		}

		assert.Contains(c, notes[EventReasonStaleBranchRetained], "it is used by é")
		assert.Contains(c, notes[EventReasonBranchStaleResolved], "Branch feature exists")
		assert.Contains(c, notes[EventReasonBranchStale], "Branch feature was not found")
		assert.Contains(c, notes[EventReasonStaleBranchDeleted], "deleting")
	}, 30*time.Second, 200*time.Millisecond)
}
