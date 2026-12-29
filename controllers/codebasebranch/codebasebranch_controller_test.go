package codebasebranch

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	coreV1 "k8s.io/api/core/v1"
	k8sErrors "k8s.io/apimachinery/pkg/api/errors"
	metaV1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	"github.com/epam/edp-codebase-operator/v2/pkg/codebasebranch"
	"github.com/epam/edp-codebase-operator/v2/pkg/codebaseimagestream"
	"github.com/epam/edp-codebase-operator/v2/pkg/platform"
	"github.com/epam/edp-codebase-operator/v2/pkg/util"
)

func TestReconcileCodebaseBranch_Reconcile_ShouldPassNotFoundCR(t *testing.T) {
	c := &codebaseApi.CodebaseBranch{}

	scheme := runtime.NewScheme()
	scheme.AddKnownTypes(codebaseApi.GroupVersion, c)
	fakeCl := fake.NewClientBuilder().WithScheme(scheme).WithRuntimeObjects(c).Build()

	// request
	req := reconcile.Request{
		NamespacedName: types.NamespacedName{
			Name:      "NewCodebaseBranch",
			Namespace: "namespace",
		},
	}

	r := ReconcileCodebaseBranch{
		client: fakeCl,
		log:    logr.Discard(),
		scheme: scheme,
	}

	res, err := r.Reconcile(context.TODO(), req)

	assert.NoError(t, err)
	assert.Equal(t, time.Duration(0), res.RequeueAfter)
}

func TestReconcileCodebaseBranch_Reconcile_ShouldFailNotFound(t *testing.T) {
	scheme := runtime.NewScheme()
	fakeCl := fake.NewClientBuilder().WithScheme(scheme).WithRuntimeObjects().Build()

	// request
	req := reconcile.Request{
		NamespacedName: types.NamespacedName{
			Name:      "NewCodebaseBranch",
			Namespace: "namespace",
		},
	}

	r := ReconcileCodebaseBranch{
		client: fakeCl,
		log:    logr.Discard(),
		scheme: scheme,
	}

	res, err := r.Reconcile(context.TODO(), req)

	assert.Error(t, err)

	if !strings.Contains(err.Error(), "no kind is registered for the type v1.Codebase") {
		t.Fatalf("wrong error returned: %s", err.Error())
	}

	assert.Equal(t, time.Duration(0), res.RequeueAfter)
}

func TestReconcileCodebaseBranch_Reconcile_ShouldReleaseFinalizerWhenCodebaseGone(t *testing.T) {
	t.Setenv("WORKING_DIR", "/tmp/1")

	now := metaV1.Now()
	cb := &codebaseApi.CodebaseBranch{
		ObjectMeta: metaV1.ObjectMeta{
			Name:              "app-main",
			Namespace:         "namespace",
			DeletionTimestamp: &now,
			Finalizers:        []string{codebaseBranchOperatorFinalizerName},
		},
		Spec: codebaseApi.CodebaseBranchSpec{
			CodebaseName: "app",
			BranchName:   "main",
		},
	}

	scheme := runtime.NewScheme()
	require.NoError(t, codebaseApi.AddToScheme(scheme))
	fakeCl := fake.NewClientBuilder().WithScheme(scheme).WithRuntimeObjects(cb).Build()

	r := ReconcileCodebaseBranch{
		client: fakeCl,
		log:    logr.Discard(),
		scheme: scheme,
	}

	res, err := r.Reconcile(context.TODO(), reconcile.Request{
		NamespacedName: types.NamespacedName{Name: "app-main", Namespace: "namespace"},
	})

	require.NoError(t, err)
	assert.Equal(t, time.Duration(0), res.RequeueAfter)

	// With the finalizer released, the fake client removes the terminating object entirely.
	err = fakeCl.Get(context.TODO(),
		types.NamespacedName{Name: "app-main", Namespace: "namespace"}, &codebaseApi.CodebaseBranch{})
	assert.True(t, k8sErrors.IsNotFound(err), "branch must be gone after finalizer release")
}

func TestReconcileCodebaseBranch_Reconcile_ShouldFailGetCodebase(t *testing.T) {
	t.Setenv("WORKING_DIR", "/tmp/1")

	c := &codebaseApi.CodebaseBranch{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "NewCodebaseBranch",
			Namespace: "namespace",
		},
		Spec: codebaseApi.CodebaseBranchSpec{
			Pipelines: map[string]string{
				"review": "review-pipeline",
				"build":  "build-pipeline",
			},
		},
	}

	scheme := runtime.NewScheme()
	scheme.AddKnownTypes(codebaseApi.GroupVersion, c)
	fakeCl := fake.NewClientBuilder().WithScheme(scheme).WithRuntimeObjects(c).Build()

	// request
	req := reconcile.Request{
		NamespacedName: types.NamespacedName{
			Name:      "NewCodebaseBranch",
			Namespace: "namespace",
		},
	}

	r := ReconcileCodebaseBranch{
		client: fakeCl,
		log:    logr.Discard(),
		scheme: scheme,
	}

	res, err := r.Reconcile(context.TODO(), req)

	require.Error(t, err)
	assert.Equal(t, time.Duration(0), res.RequeueAfter)
	assert.Contains(t, err.Error(), "failed to get Codebase")
}

func TestReconcileCodebaseBranch_Reconcile_ShouldPassDeleteCodebasebranch(t *testing.T) {
	t.Setenv("WORKING_DIR", "/tmp/1")

	cb := &codebaseApi.CodebaseBranch{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "NewCodebaseBranch",
			Namespace: "namespace",
			DeletionTimestamp: &metaV1.Time{
				Time: metaV1.Now().Time,
			},
			Finalizers: []string{codebaseBranchOperatorFinalizerName},
		},
		Spec: codebaseApi.CodebaseBranchSpec{
			CodebaseName: "NewCodebase",
			Pipelines: map[string]string{
				"review": "review-pipeline",
				"build":  "build-pipeline",
			},
		},
	}
	c := &codebaseApi.Codebase{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "NewCodebase",
			Namespace: "namespace",
		},
		Spec: codebaseApi.CodebaseSpec{
			CiTool: util.CITekton,
		},
		Status: codebaseApi.CodebaseStatus{
			Available: true,
		},
	}

	scheme := runtime.NewScheme()
	scheme.AddKnownTypes(codebaseApi.GroupVersion, c, cb)
	fakeCl := fake.NewClientBuilder().WithScheme(scheme).WithRuntimeObjects(c, cb).Build()

	// request
	req := reconcile.Request{
		NamespacedName: types.NamespacedName{
			Name:      "NewCodebaseBranch",
			Namespace: "namespace",
		},
	}

	r := ReconcileCodebaseBranch{
		client: fakeCl,
		log:    logr.Discard(),
		scheme: scheme,
	}

	res, err := r.Reconcile(context.Background(), req)

	assert.NoError(t, err)
	assert.Equal(t, time.Duration(0), res.RequeueAfter)
}

func TestReconcileCodebaseBranch_Reconcile_ShouldPassWithCreatingCIS(t *testing.T) {
	t.Setenv("WORKING_DIR", "/tmp/1")

	cb := &codebaseApi.CodebaseBranch{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "NewCodebaseBranch",
			Namespace: "namespace",
		},
		Spec: codebaseApi.CodebaseBranchSpec{
			CodebaseName: "NewCodebase",
			BranchName:   "master",
			Pipelines: map[string]string{
				"review": "review-pipeline",
				"build":  "build-pipeline",
			},
		},
		Status: codebaseApi.CodebaseBranchStatus{
			Git: codebaseApi.CodebaseBranchGitStatusBranchCreated,
		},
	}
	c := &codebaseApi.Codebase{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "NewCodebase",
			Namespace: "namespace",
		},
		Status: codebaseApi.CodebaseStatus{
			Available: true,
		},
	}
	config := &coreV1.ConfigMap{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      platform.KrciConfigMap,
			Namespace: "namespace",
		},
		Data: map[string]string{
			platform.KrciConfigContainerRegistryHost:  "stub-url",
			platform.KrciConfigContainerRegistrySpace: "stub-space",
		},
	}
	s := &coreV1.Secret{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "fake-admin-token",
			Namespace: "namespace",
		},
		Data: map[string][]byte{
			"username": []byte("j-user"),
			"password": []byte("j-token"),
		},
	}
	cis := &codebaseApi.CodebaseImageStream{}

	scheme := runtime.NewScheme()
	require.NoError(t, codebaseApi.AddToScheme(scheme))
	require.NoError(t, coreV1.AddToScheme(scheme))

	fakeCl := fake.NewClientBuilder().
		WithScheme(scheme).
		WithRuntimeObjects(c, cb, s, cis, config).
		WithStatusSubresource(cb).
		Build()

	req := reconcile.Request{
		NamespacedName: types.NamespacedName{
			Name:      "NewCodebaseBranch",
			Namespace: "namespace",
		},
	}

	r := ReconcileCodebaseBranch{
		client: fakeCl,
		log:    logr.Discard(),
		scheme: scheme,
	}

	res, err := r.Reconcile(context.TODO(), req)

	assert.NoError(t, err)
	assert.Equal(t, time.Duration(0), res.RequeueAfter)

	cisTocehck, err := codebaseimagestream.GetCodebaseImageStreamByCodebaseBaseBranchName(
		context.Background(),
		fakeCl,
		cb.Name,
		cb.Namespace,
	)
	require.NoError(t, err)
	assert.Equal(t, "stub-url/stub-space/NewCodebase", cisTocehck.Spec.ImageName)

	gotCodebaseBranch := &codebaseApi.CodebaseBranch{}

	err = fakeCl.Get(context.TODO(), types.NamespacedName{
		Name:      "NewCodebaseBranch",
		Namespace: "namespace",
	}, gotCodebaseBranch)
	if err != nil {
		t.Fatal(err)
	}

	expectedLabels := map[string]string{
		codebaseApi.CodebaseLabel:   "NewCodebase",
		codebaseApi.BranchHashLabel: codebasebranch.MakeGitBranchHash("master"),
	}
	assert.Equal(t, expectedLabels, gotCodebaseBranch.GetLabels())
}

func TestReconcileCodebaseBranch_Reconcile_ShouldRequeueWithCodebaseNotReady(t *testing.T) {
	t.Setenv("WORKING_DIR", "/tmp/1")

	cb := &codebaseApi.CodebaseBranch{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "NewCodebaseBranch",
			Namespace: "namespace",
		},
		Spec: codebaseApi.CodebaseBranchSpec{
			CodebaseName: "NewCodebase",
			BranchName:   "master",
			Pipelines: map[string]string{
				"review": "review-pipeline",
				"build":  "build-pipeline",
			},
		},
		Status: codebaseApi.CodebaseBranchStatus{
			Status: "done",
		},
	}
	c := &codebaseApi.Codebase{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "NewCodebase",
			Namespace: "namespace",
		},
		Spec: codebaseApi.CodebaseSpec{GitServer: "gitlab"},
	}
	gs := &codebaseApi.GitServer{
		ObjectMeta: metaV1.ObjectMeta{Name: "gitlab", Namespace: "namespace"},
		Spec: codebaseApi.GitServerSpec{
			URL:       "https://git.example.com",
			SecretRef: &codebaseApi.GitServerSecretRef{Name: "gitlab-secret"},
		},
	}

	scheme := runtime.NewScheme()
	scheme.AddKnownTypes(codebaseApi.GroupVersion, c, cb, gs)
	fakeCl := fake.NewClientBuilder().
		WithScheme(scheme).
		WithRuntimeObjects(c, cb, gs).
		WithStatusSubresource(cb).
		Build()

	// request
	req := reconcile.Request{
		NamespacedName: types.NamespacedName{
			Name:      "NewCodebaseBranch",
			Namespace: "namespace",
		},
	}

	r := ReconcileCodebaseBranch{
		client: fakeCl,
		log:    logr.Discard(),
		scheme: scheme,
	}

	res, err := r.Reconcile(context.TODO(), req)

	assert.NoError(t, err)
	assert.Equal(t, 5*time.Second, res.RequeueAfter)

	gotCodebaseBranch := &codebaseApi.CodebaseBranch{}

	err = fakeCl.Get(context.TODO(), types.NamespacedName{
		Name:      "NewCodebaseBranch",
		Namespace: "namespace",
	}, gotCodebaseBranch)
	if err != nil {
		t.Fatal(err)
	}

	expectedLabels := map[string]string{
		codebaseApi.CodebaseLabel:   "NewCodebase",
		codebaseApi.BranchHashLabel: codebasebranch.MakeGitBranchHash("master"),
	}
	assert.Equal(t, expectedLabels, gotCodebaseBranch.GetLabels())
}

func TestReconcileCodebaseBranch_Reconcile_ShouldInitBuildForEDPVersioning(t *testing.T) {
	t.Parallel()

	namespace := "test-namespace"
	version := "1.0.0"
	cb := &codebaseApi.CodebaseBranch{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "NewCodebaseBranch",
			Namespace: namespace,
		},
		Spec: codebaseApi.CodebaseBranchSpec{
			CodebaseName: "NewCodebase",
			BranchName:   "master",
			Version:      &version,
			Pipelines: map[string]string{
				"review": "review-pipeline",
				"build":  "build-pipeline",
			},
		},
		Status: codebaseApi.CodebaseBranchStatus{
			Git: codebaseApi.CodebaseBranchGitStatusBranchCreated,
		},
	}
	c := &codebaseApi.Codebase{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "NewCodebase",
			Namespace: namespace,
		},
		Spec: codebaseApi.CodebaseSpec{
			Versioning: codebaseApi.Versioning{
				Type: codebaseApi.VersioningTypeSemver,
			},
		},
		Status: codebaseApi.CodebaseStatus{
			Available: true,
		},
	}
	config := &coreV1.ConfigMap{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      platform.KrciConfigMap,
			Namespace: namespace,
		},
		Data: map[string]string{
			platform.KrciConfigContainerRegistryHost:  "stub-url",
			platform.KrciConfigContainerRegistrySpace: "stub-space",
		},
	}

	scheme := runtime.NewScheme()
	require.NoError(t, codebaseApi.AddToScheme(scheme))
	require.NoError(t, coreV1.AddToScheme(scheme))
	fakeCl := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(c, cb, config).
		WithStatusSubresource(cb).
		Build()

	// request
	req := reconcile.Request{
		NamespacedName: types.NamespacedName{
			Name:      "NewCodebaseBranch",
			Namespace: namespace,
		},
	}

	r := ReconcileCodebaseBranch{
		client: fakeCl,
		log:    logr.Discard(),
		scheme: scheme,
	}

	res, err := r.Reconcile(context.Background(), req)

	require.NoError(t, err)
	assert.Equal(t, time.Duration(0), res.RequeueAfter)

	gotCodebaseBranch := codebaseApi.CodebaseBranch{}
	err = fakeCl.Get(context.Background(), types.NamespacedName{
		Name:      "NewCodebaseBranch",
		Namespace: namespace,
	}, &gotCodebaseBranch)

	require.NoError(t, err)

	expectedBuildNumber := "0"

	assert.NotNil(t, gotCodebaseBranch.Status.Build)
	assert.Equal(t, &expectedBuildNumber, gotCodebaseBranch.Status.Build)
}

func TestReconcileCodebaseBranch_Reconcile_ShouldHaveFailStatus(t *testing.T) {
	cb := &codebaseApi.CodebaseBranch{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "NewCodebaseBranch",
			Namespace: "namespace",
		},
		Spec: codebaseApi.CodebaseBranchSpec{
			CodebaseName: "NewCodebase",
			BranchName:   "master",
			Pipelines: map[string]string{
				"review": "review-pipeline",
				"build":  "build-pipeline",
			},
		},
	}
	c := &codebaseApi.Codebase{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "NewCodebase",
			Namespace: "namespace",
		},
		Status: codebaseApi.CodebaseStatus{
			Available: true,
		},
	}

	scheme := runtime.NewScheme()
	require.NoError(t, codebaseApi.AddToScheme(scheme))

	fakeCl := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(c, cb).
		WithStatusSubresource(cb).
		Build()

	req := reconcile.Request{
		NamespacedName: types.NamespacedName{
			Name:      "NewCodebaseBranch",
			Namespace: "namespace",
		},
	}

	r := ReconcileCodebaseBranch{
		client: fakeCl,
		log:    logr.Discard(),
		scheme: scheme,
	}

	res, err := r.Reconcile(context.Background(), req)

	assert.Error(t, err)
	assert.Equal(t, 10*time.Second, res.RequeueAfter)

	br := &codebaseApi.CodebaseBranch{}

	err = fakeCl.Get(context.Background(),
		types.NamespacedName{
			Name:      "NewCodebaseBranch",
			Namespace: "namespace",
		},
		br)
	assert.NoError(t, err)
	assert.Equal(t, codebaseApi.Error, br.Status.Result)
	assert.Contains(t, br.Status.DetailedMessage, "not found")
}

func TestReconcileCodebaseBranch_Reconcile_ShouldSetPipelines(t *testing.T) {
	cb := &codebaseApi.CodebaseBranch{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "test-branch",
			Namespace: "default",
		},
		Spec: codebaseApi.CodebaseBranchSpec{
			CodebaseName: "test-codebase",
			BranchName:   "test-branch",
		},
	}
	c := &codebaseApi.Codebase{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "test-codebase",
			Namespace: "default",
		},
		Spec: codebaseApi.CodebaseSpec{
			Lang:      "go",
			Framework: "gin",
			BuildTool: "go",
			Type:      "application",
			GitServer: "test-gs",
			CiTool:    util.CITekton,
			Versioning: codebaseApi.Versioning{
				Type: codebaseApi.VersioningTypDefault,
			},
		},
	}

	gs := &codebaseApi.GitServer{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "test-gs",
			Namespace: "default",
		},
		Spec: codebaseApi.GitServerSpec{
			GitProvider: codebaseApi.GitProviderGithub,
		},
	}

	scheme := runtime.NewScheme()
	require.NoError(t, codebaseApi.AddToScheme(scheme))

	fakeCl := fake.NewClientBuilder().WithScheme(scheme).WithObjects(c, cb, gs).Build()

	req := reconcile.Request{
		NamespacedName: types.NamespacedName{
			Name:      "test-branch",
			Namespace: "default",
		},
	}

	controller := NewReconcileCodebaseBranch(fakeCl, scheme, logr.Discard())

	res, err := controller.Reconcile(context.Background(), req)

	require.NoError(t, err)
	assert.Equal(t, time.Duration(0), res.RequeueAfter)

	updatedCb := &codebaseApi.CodebaseBranch{}
	err = fakeCl.Get(
		context.Background(),
		types.NamespacedName{
			Name:      "test-branch",
			Namespace: "default",
		},
		updatedCb,
	)

	require.NoError(t, err)
	require.Len(t, updatedCb.Spec.Pipelines, 2)
	require.Contains(t, updatedCb.Spec.Pipelines, "review")
	assert.Equal(t, "github-go-gin-app-review", updatedCb.Spec.Pipelines["review"])
	require.Contains(t, updatedCb.Spec.Pipelines, "build")
	assert.Equal(t, "github-go-gin-app-build-default", updatedCb.Spec.Pipelines["build"])
}

func TestReconcileCodebaseBranch_Reconcile_FailedToSetPipelines_GitServerNotFound(t *testing.T) {
	cb := &codebaseApi.CodebaseBranch{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "test-branch",
			Namespace: "default",
		},
		Spec: codebaseApi.CodebaseBranchSpec{
			CodebaseName: "test-codebase",
			BranchName:   "test-branch",
		},
	}
	c := &codebaseApi.Codebase{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "test-codebase",
			Namespace: "default",
		},
		Spec: codebaseApi.CodebaseSpec{
			Lang:      "go",
			Framework: "gin",
			BuildTool: "go",
			Type:      "application",
			GitServer: "test-gs",
			CiTool:    util.CITekton,
			Versioning: codebaseApi.Versioning{
				Type: codebaseApi.VersioningTypDefault,
			},
		},
	}

	scheme := runtime.NewScheme()
	require.NoError(t, codebaseApi.AddToScheme(scheme))

	fakeCl := fake.NewClientBuilder().WithScheme(scheme).WithObjects(c, cb).Build()

	req := reconcile.Request{
		NamespacedName: types.NamespacedName{
			Name:      "test-branch",
			Namespace: "default",
		},
	}

	controller := NewReconcileCodebaseBranch(fakeCl, scheme, logr.Discard())

	_, err := controller.Reconcile(context.Background(), req)

	require.Error(t, err)
	require.Contains(t, err.Error(), "failed to get GitServer")
}

func TestReconcileCodebaseBranch_Reconcile_ShouldSkipPipelinesForGitLab(t *testing.T) {
	cb := &codebaseApi.CodebaseBranch{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "test-branch",
			Namespace: "default",
		},
		Spec: codebaseApi.CodebaseBranchSpec{
			CodebaseName: "test-codebase",
			BranchName:   "test-branch",
		},
	}
	c := &codebaseApi.Codebase{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "test-codebase",
			Namespace: "default",
		},
		Spec: codebaseApi.CodebaseSpec{
			Lang:      "go",
			Framework: "gin",
			BuildTool: "go",
			Type:      "application",
			GitServer: "test-gs",
			CiTool:    util.CIGitLab,
			Versioning: codebaseApi.Versioning{
				Type: codebaseApi.VersioningTypDefault,
			},
		},
	}
	gs := &codebaseApi.GitServer{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "test-gs",
			Namespace: "default",
		},
		Spec: codebaseApi.GitServerSpec{
			GitProvider: codebaseApi.GitProviderGithub,
			URL:         "https://github.com",
			SecretRef:   &codebaseApi.GitServerSecretRef{Name: "github-secret"},
		},
	}

	scheme := runtime.NewScheme()
	require.NoError(t, codebaseApi.AddToScheme(scheme))

	fakeCl := fake.NewClientBuilder().WithScheme(scheme).WithObjects(c, cb, gs).WithStatusSubresource(cb).Build()

	req := reconcile.Request{
		NamespacedName: types.NamespacedName{
			Name:      "test-branch",
			Namespace: "default",
		},
	}

	controller := NewReconcileCodebaseBranch(fakeCl, scheme, logr.Discard())

	_, err := controller.Reconcile(context.Background(), req)

	require.NoError(t, err)

	updatedCb := &codebaseApi.CodebaseBranch{}
	err = fakeCl.Get(
		context.Background(),
		types.NamespacedName{
			Name:      "test-branch",
			Namespace: "default",
		},
		updatedCb,
	)

	require.NoError(t, err)
	assert.Nil(t, updatedCb.Spec.Pipelines)
}

func TestSetDefaultValues_ShouldSkipForGitLab(t *testing.T) {
	cb := &codebaseApi.CodebaseBranch{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "test-branch",
			Namespace: "default",
		},
		Spec: codebaseApi.CodebaseBranchSpec{
			CodebaseName: "test-codebase",
			BranchName:   "test-branch",
		},
	}
	c := &codebaseApi.Codebase{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "test-codebase",
			Namespace: "default",
		},
		Spec: codebaseApi.CodebaseSpec{
			CiTool: util.CIGitLab,
		},
	}

	scheme := runtime.NewScheme()
	require.NoError(t, codebaseApi.AddToScheme(scheme))

	fakeCl := fake.NewClientBuilder().WithScheme(scheme).WithObjects(c, cb).Build()

	r := NewReconcileCodebaseBranch(fakeCl, scheme, logr.Discard())

	changed, err := r.setDefaultValues(context.Background(), cb, c)

	require.NoError(t, err)
	assert.False(t, changed)
	assert.Nil(t, cb.Spec.Pipelines)
}

func TestReconcileCodebaseBranch_setSuccessStatus_PreservesStaleCondition(t *testing.T) {
	cb := &codebaseApi.CodebaseBranch{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "app-main",
			Namespace: "namespace",
		},
		Spec: codebaseApi.CodebaseBranchSpec{
			CodebaseName: "app",
			BranchName:   "main",
		},
		Status: codebaseApi.CodebaseBranchStatus{
			Conditions: []metaV1.Condition{{
				Type:               codebaseApi.ConditionStale,
				Status:             metaV1.ConditionTrue,
				Reason:             codebaseApi.ReasonBranchNotFoundInGit,
				Message:            "Branch was not found in the git repository",
				LastTransitionTime: metaV1.Now(),
			}},
		},
	}

	scheme := runtime.NewScheme()
	require.NoError(t, codebaseApi.AddToScheme(scheme))

	fakeCl := fake.NewClientBuilder().
		WithScheme(scheme).
		WithRuntimeObjects(cb).
		WithStatusSubresource(cb).
		Build()

	r := ReconcileCodebaseBranch{
		client: fakeCl,
		log:    logr.Discard(),
		scheme: scheme,
	}

	require.NoError(t, r.setSuccessStatus(context.TODO(), cb.DeepCopy(), codebaseApi.CIConfiguration))

	updated := &codebaseApi.CodebaseBranch{}
	require.NoError(t, fakeCl.Get(context.TODO(),
		types.NamespacedName{Name: "app-main", Namespace: "namespace"}, updated))

	require.Len(t, updated.Status.Conditions, 1,
		"the Stale condition must survive the success-status rewrite")
	assert.Equal(t, codebaseApi.ConditionStale, updated.Status.Conditions[0].Type)
	assert.Equal(t, metaV1.ConditionTrue, updated.Status.Conditions[0].Status)
}
