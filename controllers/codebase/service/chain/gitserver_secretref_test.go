package chain

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/go-logr/logr"
	"github.com/go-logr/logr/funcr"
	"github.com/go-resty/resty/v2"
	"github.com/jarcoal/httpmock"
	"github.com/stretchr/testify/assert"
	testify "github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	gitproviderv2 "github.com/epam/edp-codebase-operator/v2/pkg/git"
	gitmocks "github.com/epam/edp-codebase-operator/v2/pkg/git/mocks"
	"github.com/epam/edp-codebase-operator/v2/pkg/gitprovider"
	"github.com/epam/edp-codebase-operator/v2/pkg/gitprovider/mocks"
	"github.com/epam/edp-codebase-operator/v2/pkg/util"
)

const modeTestNamespace = "default"

func fullGitServerSecret(name string) *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: modeTestNamespace},
		Data: map[string][]byte{
			util.GitServerSecretTokenField:         []byte("tkn"),
			util.GitServerSecretUserNameField:      []byte("bot"),
			util.GitServerSecretWebhookSecretField: []byte("hook-secret"),
		},
	}
}

func secretRefGitLabServer() *codebaseApi.GitServer {
	return &codebaseApi.GitServer{
		ObjectMeta: metav1.ObjectMeta{Name: "gitlab", Namespace: modeTestNamespace},
		Spec: codebaseApi.GitServerSpec{
			GitProvider: codebaseApi.GitProviderGitlab,
			URL:         "https://gitlab.example.com",
			SecretRef:   &codebaseApi.GitServerSecretRef{Name: "gitlab-secret"},
		},
	}
}

func legacyGitLabServer() *codebaseApi.GitServer {
	gitServer := secretRefGitLabServer()
	gitServer.Spec.SecretRef = nil
	gitServer.Spec.NameSshKeySecret = "gitlab-secret"
	gitServer.Spec.GitUser = "git"
	gitServer.Spec.SshPort = 22

	return gitServer
}

func modeTestScheme(t *testing.T) *runtime.Scheme {
	t.Helper()

	scheme := runtime.NewScheme()
	require.NoError(t, codebaseApi.AddToScheme(scheme))
	require.NoError(t, corev1.AddToScheme(scheme))

	return scheme
}

func expectEmptyProject(git *gitmocks.MockGit) {
	git.EXPECT().Init(testify.Anything, testify.Anything).Return(nil)
	git.EXPECT().Commit(testify.Anything, testify.Anything, "Initial commit", testify.Anything).Return(nil)
	git.EXPECT().GetCurrentBranchName(testify.Anything, testify.Anything).Return("main", nil)
	git.EXPECT().RemoveBranch(testify.Anything, testify.Anything, "master").Return(nil)
}

func expectFirstPush(git *gitmocks.MockGit, repoURL string) {
	git.EXPECT().ResolveRemoteReference(testify.Anything, repoURL, "main").
		Return("", gitproviderv2.ErrReferenceNotFound)
	git.EXPECT().AddRemoteLink(testify.Anything, testify.Anything, repoURL).Return(nil)
	git.EXPECT().Push(testify.Anything, testify.Anything, testify.Anything, testify.Anything).Return(nil)
}

func TestPutProject_ServeRequest_SecretRef(t *testing.T) {
	t.Setenv(util.WorkDirEnv, t.TempDir())

	gitServer := secretRefGitLabServer()
	codebase := &codebaseApi.Codebase{
		ObjectMeta: metav1.ObjectMeta{Name: "test-app", Namespace: modeTestNamespace},
		Spec: codebaseApi.CodebaseSpec{
			Strategy:      codebaseApi.Create,
			GitServer:     gitServer.Name,
			GitUrlPath:    "/group/test-app",
			DefaultBranch: "main",
			EmptyProject:  true,
		},
	}

	k8sClient := fake.NewClientBuilder().
		WithScheme(modeTestScheme(t)).
		WithObjects(codebase, gitServer, fullGitServerSecret("gitlab-secret")).
		WithStatusSubresource(codebase).
		Build()

	git := gitmocks.NewMockGit(t)
	expectEmptyProject(git)
	expectFirstPush(git, "https://gitlab.example.com/group/test-app.git")

	var gitServerConfigs []gitproviderv2.Config

	gitFactory := func(cfg gitproviderv2.Config) gitproviderv2.Git {
		// The zero Config is the client without credentials for local operations.
		if cfg != (gitproviderv2.Config{}) {
			gitServerConfigs = append(gitServerConfigs, cfg)
		}

		return git
	}

	api := mocks.NewMockGitProjectProvider(t)
	api.EXPECT().ProjectExists(testify.Anything, "https://gitlab.example.com", "tkn", "group/test-app").
		Return(false, nil)
	api.EXPECT().
		CreateProject(testify.Anything, "https://gitlab.example.com", "tkn", "group/test-app", testify.Anything).
		Return(nil)
	api.EXPECT().
		SetDefaultBranch(testify.Anything, "https://gitlab.example.com", "tkn", "group/test-app", "main").
		Return(nil)

	var apiTokens []string

	apiFactory := func(_ *codebaseApi.GitServer, token string) (gitprovider.GitProjectProvider, error) {
		apiTokens = append(apiTokens, token)

		return api, nil
	}

	h := NewPutProject(k8sClient, nil, apiFactory, gitFactory)

	require.NoError(t, h.ServeRequest(ctrl.LoggerInto(context.Background(), logr.Discard()), codebase))

	require.NotEmpty(t, gitServerConfigs)

	for _, cfg := range gitServerConfigs {
		assert.Equal(t, gitproviderv2.Config{Token: "tkn", Username: "bot"}, cfg)
	}

	assert.Equal(t, []string{"tkn", "tkn", "tkn"}, apiTokens, "the token is read for each API operation")

	got := &codebaseApi.Codebase{}
	require.NoError(t, k8sClient.Get(context.Background(), client.ObjectKeyFromObject(codebase), got))
	assert.Equal(t, util.ProjectPushedStatus, got.Status.Git)
}

func TestCodebaseChain_RefusedGitServer(t *testing.T) {
	noURL := secretRefGitLabServer()
	noURL.Spec.URL = ""

	gitServers := []struct {
		name      string
		gitServer *codebaseApi.GitServer
		wantErr   string
	}{
		{
			name:      "legacy",
			gitServer: legacyGitLabServer(),
			wantErr:   "GitServer gitlab has no secretRef: set spec.secretRef.name, see the GitServer status",
		},
		{
			name:      "no url",
			gitServer: noURL,
			wantErr: "GitServer gitlab has no url: set spec.url, " +
				"for example https://git.example.com or https://git.example.com:8443",
		},
	}

	type handler interface {
		ServeRequest(ctx context.Context, codebase *codebaseApi.Codebase) error
	}

	gitFactory := func(gitproviderv2.Config) gitproviderv2.Git { return gitmocks.NewMockGit(t) }

	tests := map[string]struct {
		ciTool  string
		handler func(k8sClient client.Client) handler
	}{
		"PutGitWebRepoUrl": {
			ciTool:  util.CITekton,
			handler: func(k8sClient client.Client) handler { return NewPutGitWebRepoUrl(k8sClient) },
		},
		"PutProject": {
			ciTool: util.CITekton,
			handler: func(k8sClient client.Client) handler {
				return NewPutProject(k8sClient, nil, nil, gitFactory)
			},
		},
		"PutWebHook": {
			ciTool:  util.CITekton,
			handler: func(k8sClient client.Client) handler { return NewPutWebHook(k8sClient, resty.New()) },
		},
		"PutGitLabCIConfig": {
			ciTool: util.CIGitLab,
			handler: func(k8sClient client.Client) handler {
				return NewPutGitLabCIConfig(k8sClient, nil, gitFactory)
			},
		},
	}

	for name, tt := range tests {
		for _, server := range gitServers {
			t.Run(name+": "+server.name, func(t *testing.T) {
				t.Setenv(util.WorkDirEnv, t.TempDir())

				codebase := &codebaseApi.Codebase{
					ObjectMeta: metav1.ObjectMeta{Name: "test-app", Namespace: modeTestNamespace},
					Spec: codebaseApi.CodebaseSpec{
						Strategy:      codebaseApi.Create,
						GitServer:     "gitlab",
						GitUrlPath:    "/group/test-app",
						DefaultBranch: "main",
						CiTool:        tt.ciTool,
					},
				}

				k8sClient := fake.NewClientBuilder().
					WithScheme(modeTestScheme(t)).
					WithObjects(codebase, server.gitServer.DeepCopy(), fullGitServerSecret("gitlab-secret")).
					WithStatusSubresource(codebase).
					Build()

				err := tt.handler(k8sClient).ServeRequest(ctrl.LoggerInto(context.Background(), logr.Discard()), codebase)

				require.ErrorContains(t, err, server.wantErr)
				assert.Contains(t, codebase.Status.DetailedMessage, server.wantErr)
				assert.Equal(t, util.StatusFailed, codebase.Status.Status)
			})
		}
	}
}

func TestDeleteWebHook_ServeRequest_RefusedURL(t *testing.T) {
	gitServer := secretRefGitLabServer()
	gitServer.Spec.URL = "https://bot:s3cret@gitlab.example.com"

	codebase := &codebaseApi.Codebase{
		ObjectMeta: metav1.ObjectMeta{Name: "test-app", Namespace: modeTestNamespace},
		Spec: codebaseApi.CodebaseSpec{
			GitServer:  gitServer.Name,
			GitUrlPath: "/group/test-app",
			CiTool:     util.CITekton,
		},
		Status: codebaseApi.CodebaseStatus{WebHookRef: "1"},
	}

	k8sClient := fake.NewClientBuilder().
		WithScheme(modeTestScheme(t)).
		WithObjects(gitServer, fullGitServerSecret("gitlab-secret")).
		Build()

	restyClient := resty.New()
	httpmock.ActivateNonDefault(restyClient.GetClient())

	defer httpmock.DeactivateAndReset()

	var logs strings.Builder

	logger := funcr.New(func(prefix, args string) { fmt.Fprintln(&logs, prefix, args) }, funcr.Options{})

	require.NoError(t, NewDeleteWebHook(k8sClient, restyClient, logger).
		ServeRequest(ctrl.LoggerInto(context.Background(), logger), codebase))

	assert.Contains(t, logs.String(), "GitServer gitlab: spec.url must be https://host")
	assert.NotContains(t, logs.String(), "s3cret")
	assert.Zero(t, httpmock.GetTotalCallCount())
}

func TestPrepareGitRepository_RefusedURLNotPrinted(t *testing.T) {
	t.Setenv(util.WorkDirEnv, t.TempDir())

	gitServer := secretRefGitLabServer()
	gitServer.Spec.URL = "https://bot:s3cret@gitlab.example.com"

	codebase := &codebaseApi.Codebase{
		ObjectMeta: metav1.ObjectMeta{Name: "test-app", Namespace: modeTestNamespace},
		Spec:       codebaseApi.CodebaseSpec{GitServer: gitServer.Name, GitUrlPath: "/group/test-app"},
	}

	k8sClient := fake.NewClientBuilder().
		WithScheme(modeTestScheme(t)).
		WithObjects(gitServer, fullGitServerSecret("gitlab-secret")).
		Build()

	var logs strings.Builder

	logger := funcr.New(func(prefix, args string) { fmt.Fprintln(&logs, prefix, args) }, funcr.Options{})

	_, err := PrepareGitRepository(
		ctrl.LoggerInto(context.Background(), logger), k8sClient, codebase, gitproviderv2.NewGitProviderFactory)

	assert.NotContains(t, logs.String(), "s3cret")
	require.EqualError(t, err, gitServer.CheckURL().Error())
}

func TestPutWebHook_ServeRequest_SecretRef(t *testing.T) {
	restyClient := resty.New()
	httpmock.ActivateNonDefault(restyClient.GetClient())

	defer httpmock.DeactivateAndReset()

	gitServer := secretRefGitLabServer()
	gitServer.Spec.WebhookUrl = "https://hooks.example.com"

	codebase := &codebaseApi.Codebase{
		ObjectMeta: metav1.ObjectMeta{Name: "test-app", Namespace: modeTestNamespace},
		Spec: codebaseApi.CodebaseSpec{
			GitServer:  gitServer.Name,
			GitUrlPath: "/group/test-app",
			CiTool:     util.CITekton,
		},
	}

	k8sClient := fake.NewClientBuilder().
		WithScheme(modeTestScheme(t)).
		WithObjects(codebase, gitServer, fullGitServerSecret("gitlab-secret")).
		WithStatusSubresource(codebase).
		Build()

	hooks := regexp.MustCompile(`^https://gitlab\.example\.com/api/v4/projects/.+/hooks$`)

	httpmock.RegisterRegexpResponder(http.MethodGet, hooks, httpmock.NewStringResponder(http.StatusOK, "[]"))

	var (
		gotToken string
		gotBody  string
	)

	httpmock.RegisterRegexpResponder(http.MethodPost, hooks, func(req *http.Request) (*http.Response, error) {
		gotToken = req.Header.Get("PRIVATE-TOKEN")

		body, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}

		gotBody = string(body)

		return httpmock.NewJsonResponse(http.StatusCreated, map[string]any{"id": 7, "url": "https://hooks.example.com"})
	})

	err := NewPutWebHook(k8sClient, restyClient).
		ServeRequest(ctrl.LoggerInto(context.Background(), logr.Discard()), codebase)
	require.NoError(t, err)

	assert.Equal(t, "tkn", gotToken)
	assert.Contains(t, gotBody, `"token":"hook-secret"`)
	assert.Equal(t, "7", codebase.Status.WebHookRef)
}
