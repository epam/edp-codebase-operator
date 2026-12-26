package stalecheck

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/go-logr/logr/funcr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/tools/record"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	pipelineApi "github.com/epam/edp-cd-pipeline-operator/v2/api/v1"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	gitproviderv2 "github.com/epam/edp-codebase-operator/v2/pkg/git"
	gitmocks "github.com/epam/edp-codebase-operator/v2/pkg/git/mocks"
)

const testNamespace = "default"

func newScheme(t *testing.T) *runtime.Scheme {
	t.Helper()

	scheme := runtime.NewScheme()
	require.NoError(t, codebaseApi.AddToScheme(scheme))
	require.NoError(t, corev1.AddToScheme(scheme))

	return scheme
}

func newCodebase() *codebaseApi.Codebase {
	return &codebaseApi.Codebase{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "app",
			Namespace: testNamespace,
		},
		Spec: codebaseApi.CodebaseSpec{
			GitServer:     "gitlab",
			GitUrlPath:    "/owner/app",
			DefaultBranch: "main",
		},
	}
}

func newBranch(name, branchName, gitStatus string) *codebaseApi.CodebaseBranch {
	return &codebaseApi.CodebaseBranch{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: testNamespace,
		},
		Spec: codebaseApi.CodebaseBranchSpec{
			CodebaseName: "app",
			BranchName:   branchName,
		},
		Status: codebaseApi.CodebaseBranchStatus{
			Git: gitStatus,
		},
	}
}

func newGitServerWithSecret() (*codebaseApi.GitServer, *corev1.Secret) {
	gitServer := &codebaseApi.GitServer{
		ObjectMeta: metav1.ObjectMeta{Name: "gitlab", Namespace: testNamespace},
		Spec: codebaseApi.GitServerSpec{
			GitHost:          "gitlab.example.com",
			GitProvider:      codebaseApi.GitProviderGitlab,
			NameSshKeySecret: "gitlab-secret",
		},
	}
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "gitlab-secret", Namespace: testNamespace},
		Data:       map[string][]byte{"token": []byte("token"), "username": []byte("user")},
	}

	return gitServer, secret
}

func newChecker(
	t *testing.T,
	k8sClient client.Client,
	gitClient gitproviderv2.Git,
	recorder record.EventRecorder,
) *Checker {
	t.Helper()

	factory := func(gitproviderv2.Config) gitproviderv2.Git {
		return gitClient
	}

	mark := NewMarkAction(k8sClient, recorder)

	return NewChecker(k8sClient, testNamespace, 0, factory, mark, NewCleanupAction(k8sClient, recorder, mark))
}

func getBranch(t *testing.T, k8sClient client.Client, name string) *codebaseApi.CodebaseBranch {
	t.Helper()

	branch := &codebaseApi.CodebaseBranch{}
	require.NoError(t, k8sClient.Get(context.Background(), client.ObjectKey{Namespace: testNamespace, Name: name}, branch))

	return branch
}

func TestChecker_MarksMissingBranchStale(t *testing.T) {
	codebase := newCodebase()
	mainBranch := newBranch("app-main", "main", codebaseApi.CodebaseBranchGitStatusBranchCreated)
	featureBranch := newBranch("app-feature", "feature", codebaseApi.CodebaseBranchGitStatusBranchCreated)
	gitServer, secret := newGitServerWithSecret()

	k8sClient := fake.NewClientBuilder().
		WithScheme(newScheme(t)).
		WithObjects(codebase, mainBranch, featureBranch, gitServer, secret).
		WithStatusSubresource(mainBranch, featureBranch).
		Build()

	gitClient := gitmocks.NewMockGit(t)
	gitClient.On("ListRemoteBranches", mock.Anything, mock.Anything).Return([]string{"main"}, nil)

	recorder := record.NewFakeRecorder(10)

	newChecker(t, k8sClient, gitClient, recorder).sweep(context.Background())

	stale := getBranch(t, k8sClient, "app-feature")
	assert.True(t, meta.IsStatusConditionTrue(stale.Status.Conditions, codebaseApi.ConditionStale))
	assert.Equal(t, "true", stale.Labels[codebaseApi.StaleLabel])

	condition := meta.FindStatusCondition(stale.Status.Conditions, codebaseApi.ConditionStale)
	require.NotNil(t, condition)
	assert.Equal(t, codebaseApi.ReasonBranchNotFoundInGit, condition.Reason)

	select {
	case event := <-recorder.Events:
		assert.Contains(t, event, EventReasonBranchStale)
	default:
		t.Fatal("expected BranchStale event")
	}
}

func TestChecker_ClearsStaleMarkWhenBranchReappears(t *testing.T) {
	codebase := newCodebase()

	branch := newBranch("app-feature", "feature", codebaseApi.CodebaseBranchGitStatusBranchCreated)
	branch.Labels = map[string]string{codebaseApi.StaleLabel: "true"}
	branch.Status.Conditions = []metav1.Condition{{
		Type:               codebaseApi.ConditionStale,
		Status:             metav1.ConditionTrue,
		Reason:             codebaseApi.ReasonBranchNotFoundInGit,
		LastTransitionTime: metav1.Now(),
	}}

	gitServer, secret := newGitServerWithSecret()

	k8sClient := fake.NewClientBuilder().
		WithScheme(newScheme(t)).
		WithObjects(codebase, branch, gitServer, secret).
		WithStatusSubresource(branch).
		Build()

	gitClient := gitmocks.NewMockGit(t)
	gitClient.On("ListRemoteBranches", mock.Anything, mock.Anything).Return([]string{"main", "feature"}, nil)

	recorder := record.NewFakeRecorder(10)

	newChecker(t, k8sClient, gitClient, recorder).sweep(context.Background())

	updated := getBranch(t, k8sClient, "app-feature")
	assert.False(t, meta.IsStatusConditionTrue(updated.Status.Conditions, codebaseApi.ConditionStale))
	assert.NotContains(t, updated.Labels, codebaseApi.StaleLabel)

	select {
	case event := <-recorder.Events:
		assert.Contains(t, event, EventReasonBranchStaleResolved)
	default:
		t.Fatal("expected BranchStaleResolved event")
	}
}

func TestChecker_DoesNotMarkOnGitError(t *testing.T) {
	codebase := newCodebase()
	branch := newBranch("app-feature", "feature", codebaseApi.CodebaseBranchGitStatusBranchCreated)
	gitServer, secret := newGitServerWithSecret()

	k8sClient := fake.NewClientBuilder().
		WithScheme(newScheme(t)).
		WithObjects(codebase, branch, gitServer, secret).
		WithStatusSubresource(branch).
		Build()

	gitClient := gitmocks.NewMockGit(t)
	gitClient.On("ListRemoteBranches", mock.Anything, mock.Anything).Return(nil, assert.AnError)

	newChecker(t, k8sClient, gitClient, record.NewFakeRecorder(10)).sweep(context.Background())

	updated := getBranch(t, k8sClient, "app-feature")
	assert.Empty(t, updated.Status.Conditions)
	assert.NotContains(t, updated.Labels, codebaseApi.StaleLabel)
}

func TestChecker_SkipsDefaultAndUnpushedBranches(t *testing.T) {
	codebase := newCodebase()
	defaultBranch := newBranch("app-main", "main", codebaseApi.CodebaseBranchGitStatusBranchCreated)
	unpushedBranch := newBranch("app-new", "new", "")
	gitServer, secret := newGitServerWithSecret()

	k8sClient := fake.NewClientBuilder().
		WithScheme(newScheme(t)).
		WithObjects(codebase, defaultBranch, unpushedBranch, gitServer, secret).
		WithStatusSubresource(defaultBranch, unpushedBranch).
		Build()

	// Remote listing is empty: both branches are missing in git,
	// but neither is eligible for marking.
	gitClient := gitmocks.NewMockGit(t)
	gitClient.On("ListRemoteBranches", mock.Anything, mock.Anything).Return([]string{}, nil)

	newChecker(t, k8sClient, gitClient, record.NewFakeRecorder(10)).sweep(context.Background())

	for _, name := range []string{"app-main", "app-new"} {
		updated := getBranch(t, k8sClient, name)
		assert.Empty(t, updated.Status.Conditions, name)
		assert.NotContains(t, updated.Labels, codebaseApi.StaleLabel, name)
	}
}

func TestMarkAction_IdempotentWhenAlreadyStale(t *testing.T) {
	branch := newBranch("app-feature", "feature", codebaseApi.CodebaseBranchGitStatusBranchCreated)
	branch.Labels = map[string]string{codebaseApi.StaleLabel: "true"}
	branch.Status.Conditions = []metav1.Condition{{
		Type:               codebaseApi.ConditionStale,
		Status:             metav1.ConditionTrue,
		Reason:             codebaseApi.ReasonBranchNotFoundInGit,
		Message:            "Branch was not found in the git repository",
		LastTransitionTime: metav1.Now(),
	}}

	k8sClient := fake.NewClientBuilder().
		WithScheme(newScheme(t)).
		WithObjects(branch).
		WithStatusSubresource(branch).
		Build()

	recorder := record.NewFakeRecorder(10)
	action := NewMarkAction(k8sClient, recorder)

	require.NoError(t, action.Apply(context.Background(), branch, Verdict{ExistsInGit: false}))

	select {
	case event := <-recorder.Events:
		t.Fatalf("expected no events for already-stale branch, got %s", event)
	default:
	}
}

// autoCleanupCodebase opts the codebase into the "auto" strategy, which is the only
// strategy that acts on the deployment usage snapshot.
func autoCleanupCodebase() *codebaseApi.Codebase {
	codebase := newCodebase()
	codebase.Annotations = map[string]string{
		codebaseApi.BranchCleanupStrategyAnnotation: codebaseApi.BranchCleanupStrategyAuto,
	}

	return codebase
}

// The sweep resolves the retaining resource from a single namespace-wide snapshot, so a
// branch a CDPipeline consumes must survive the sweep and be marked rather than deleted.
func TestChecker_RetainsStaleBranchUsedByCDPipeline(t *testing.T) {
	codebase := autoCleanupCodebase()
	featureBranch := newBranch("app-feature", "feature", codebaseApi.CodebaseBranchGitStatusBranchCreated)
	gitServer, secret := newGitServerWithSecret()

	pipeline := &pipelineApi.CDPipeline{}
	pipeline.Name = "demo"
	pipeline.Namespace = testNamespace
	pipeline.Spec.InputDockerStreams = []string{"app-feature"}
	pipeline.Spec.DeploymentType = "container"

	scheme := newScheme(t)
	require.NoError(t, pipelineApi.AddToScheme(scheme))

	k8sClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(codebase, featureBranch, gitServer, secret, pipeline).
		WithStatusSubresource(featureBranch).
		Build()

	gitClient := gitmocks.NewMockGit(t)
	gitClient.On("ListRemoteBranches", mock.Anything, mock.Anything).Return([]string{"main"}, nil)

	recorder := record.NewFakeRecorder(10)

	newChecker(t, k8sClient, gitClient, recorder).sweep(context.Background())

	retained := getBranch(t, k8sClient, "app-feature")
	assert.True(t, meta.IsStatusConditionTrue(retained.Status.Conditions, codebaseApi.ConditionStale))

	condition := meta.FindStatusCondition(retained.Status.Conditions, codebaseApi.ConditionStale)
	require.NotNil(t, condition)
	assert.Contains(t, condition.Message, "retained because it is used by CDPipeline demo")

	select {
	case event := <-recorder.Events:
		assert.Contains(t, event, EventReasonStaleBranchRetained)
	default:
		t.Fatal("expected StaleBranchRetained event")
	}
}

func TestChecker_DeletesUnusedStaleBranchUnderAutoStrategy(t *testing.T) {
	codebase := autoCleanupCodebase()
	featureBranch := newBranch("app-feature", "feature", codebaseApi.CodebaseBranchGitStatusBranchCreated)
	gitServer, secret := newGitServerWithSecret()

	scheme := newScheme(t)
	require.NoError(t, pipelineApi.AddToScheme(scheme))

	k8sClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(codebase, featureBranch, gitServer, secret).
		WithStatusSubresource(featureBranch).
		Build()

	gitClient := gitmocks.NewMockGit(t)
	gitClient.On("ListRemoteBranches", mock.Anything, mock.Anything).Return([]string{"main"}, nil)

	newChecker(t, k8sClient, gitClient, record.NewFakeRecorder(10)).sweep(context.Background())

	err := k8sClient.Get(context.Background(),
		client.ObjectKey{Namespace: testNamespace, Name: "app-feature"}, &codebaseApi.CodebaseBranch{})
	assert.True(t, apierrors.IsNotFound(err), "unused stale branch must be deleted")
}

// The snapshot must not leak between strategies: a branch of a codebase that only marks
// keeps the plain stale message even when a CDPipeline consumes it.
func TestChecker_MarkStrategyIgnoresDeploymentUsage(t *testing.T) {
	codebase := newCodebase()
	featureBranch := newBranch("app-feature", "feature", codebaseApi.CodebaseBranchGitStatusBranchCreated)
	gitServer, secret := newGitServerWithSecret()

	pipeline := &pipelineApi.CDPipeline{}
	pipeline.Name = "demo"
	pipeline.Namespace = testNamespace
	pipeline.Spec.InputDockerStreams = []string{"app-feature"}
	pipeline.Spec.DeploymentType = "container"

	scheme := newScheme(t)
	require.NoError(t, pipelineApi.AddToScheme(scheme))

	k8sClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(codebase, featureBranch, gitServer, secret, pipeline).
		WithStatusSubresource(featureBranch).
		Build()

	gitClient := gitmocks.NewMockGit(t)
	gitClient.On("ListRemoteBranches", mock.Anything, mock.Anything).Return([]string{"main"}, nil)

	recorder := record.NewFakeRecorder(10)

	newChecker(t, k8sClient, gitClient, recorder).sweep(context.Background())

	marked := getBranch(t, k8sClient, "app-feature")
	condition := meta.FindStatusCondition(marked.Status.Conditions, codebaseApi.ConditionStale)
	require.NotNil(t, condition)
	assert.Equal(t, "Branch was not found in the git repository", condition.Message)

	select {
	case event := <-recorder.Events:
		assert.Contains(t, event, EventReasonBranchStale)
	default:
		t.Fatal("expected BranchStale event")
	}
}

// If deployment usage cannot be resolved the sweep must stop: acting on an unknown usage
// set could delete a branch a CDPipeline still consumes.
func TestChecker_SkipsSweepWhenUsageCannotBeResolved(t *testing.T) {
	codebase := autoCleanupCodebase()
	featureBranch := newBranch("app-feature", "feature", codebaseApi.CodebaseBranchGitStatusBranchCreated)
	gitServer, secret := newGitServerWithSecret()

	scheme := newScheme(t)
	require.NoError(t, pipelineApi.AddToScheme(scheme))

	k8sClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(codebase, featureBranch, gitServer, secret).
		WithStatusSubresource(featureBranch).
		WithInterceptorFuncs(interceptor.Funcs{
			List: func(
				ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption,
			) error {
				if _, ok := list.(*pipelineApi.CDPipelineList); ok {
					return apierrors.NewForbidden(
						schema.GroupResource{Group: "v2.edp.epam.com", Resource: "cdpipelines"},
						"", errors.New("no access"))
				}

				return c.List(ctx, list, opts...)
			},
		}).
		Build()

	gitClient := gitmocks.NewMockGit(t)

	newChecker(t, k8sClient, gitClient, record.NewFakeRecorder(10)).sweep(context.Background())

	// Neither deleted nor marked: the sweep returned before applying any verdict.
	untouched := getBranch(t, k8sClient, "app-feature")
	assert.Empty(t, untouched.Status.Conditions)
	assert.NotContains(t, untouched.Labels, codebaseApi.StaleLabel)
}

func TestChecker_GitServerMode(t *testing.T) {
	tests := []struct {
		name       string
		spec       codebaseApi.GitServerSpec
		wantURL    string
		wantConfig gitproviderv2.Config
	}{
		{
			name: "secretRef: HTTPS with the secret username and token, id_rsa ignored",
			spec: codebaseApi.GitServerSpec{
				GitHost:     "gitlab.example.com",
				GitProvider: codebaseApi.GitProviderGitlab,
				HttpsPort:   443,
				SecretRef:   &codebaseApi.GitServerSecretRef{Name: "gitlab-secret"},
			},
			wantURL: "https://gitlab.example.com/owner/app.git",
			wantConfig: gitproviderv2.Config{
				Token:    "tkn",
				Username: "bot",
			},
		},
		{
			name: "nameSshKeySecret: SSH with gitUser, port 22 without sshPort",
			spec: codebaseApi.GitServerSpec{
				GitHost:          "gitlab.example.com",
				GitProvider:      codebaseApi.GitProviderGitlab,
				GitUser:          "git",
				HttpsPort:        443,
				NameSshKeySecret: "gitlab-secret",
			},
			wantURL: "git@gitlab.example.com:owner/app.git",
			wantConfig: gitproviderv2.Config{
				SSHKey:  "ssh-key",
				SSHUser: "git",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			codebase := newCodebase()

			gitServer := &codebaseApi.GitServer{
				ObjectMeta: metav1.ObjectMeta{Name: codebase.Spec.GitServer, Namespace: testNamespace},
				Spec:       tt.spec,
			}
			secret := &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{Name: "gitlab-secret", Namespace: testNamespace},
				Data: map[string][]byte{
					"token":        []byte("tkn"),
					"username":     []byte("bot"),
					"secretString": []byte("hook-secret"),
					"id_rsa":       []byte("ssh-key"),
				},
			}

			k8sClient := fake.NewClientBuilder().
				WithScheme(newScheme(t)).
				WithObjects(
					codebase,
					gitServer,
					secret,
					newBranch("app-feature", "feature", codebaseApi.CodebaseBranchGitStatusBranchCreated),
				).
				WithStatusSubresource(&codebaseApi.CodebaseBranch{}).
				Build()

			gitClient := gitmocks.NewMockGit(t)
			gitClient.EXPECT().ListRemoteBranches(mock.Anything, tt.wantURL).Return([]string{"main"}, nil)

			var configs []gitproviderv2.Config

			factory := func(cfg gitproviderv2.Config) gitproviderv2.Git {
				configs = append(configs, cfg)

				return gitClient
			}

			recorder := record.NewFakeRecorder(10)
			mark := NewMarkAction(k8sClient, recorder)
			checker := NewChecker(k8sClient, testNamespace, 0, factory, mark, NewCleanupAction(k8sClient, recorder, mark))

			checker.sweep(context.Background())

			assert.Equal(t, []gitproviderv2.Config{tt.wantConfig}, configs)
		})
	}
}

func TestChecker_RefusedGitHostNotPrinted(t *testing.T) {
	codebase := newCodebase()
	gitServer, secret := newGitServerWithSecret()
	gitServer.Spec.GitHost = "http://bot:s3cret@gitlab.example.com"

	k8sClient := fake.NewClientBuilder().
		WithScheme(newScheme(t)).
		WithObjects(
			codebase,
			gitServer,
			secret,
			newBranch("app-feature", "feature", codebaseApi.CodebaseBranchGitStatusBranchCreated),
		).
		WithStatusSubresource(&codebaseApi.CodebaseBranch{}).
		Build()

	var logs strings.Builder

	logger := funcr.New(func(prefix, args string) { fmt.Fprintln(&logs, prefix, args) }, funcr.Options{})

	newChecker(t, k8sClient, gitmocks.NewMockGit(t), record.NewFakeRecorder(10)).
		sweep(ctrl.LoggerInto(context.Background(), logger))

	assert.Contains(t, logs.String(), "spec.gitHost must be a host name")
	assert.NotContains(t, logs.String(), "s3cret")
	assert.Empty(t, getBranch(t, k8sClient, "app-feature").Status.Conditions)
}
