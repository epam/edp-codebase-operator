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
			util.PrivateSShKeyName:                 []byte("ssh-key"),
		},
	}
}

func secretRefGitLabServer() *codebaseApi.GitServer {
	return &codebaseApi.GitServer{
		ObjectMeta: metav1.ObjectMeta{Name: "gitlab", Namespace: modeTestNamespace},
		Spec: codebaseApi.GitServerSpec{
			GitProvider: codebaseApi.GitProviderGitlab,
			GitHost:     "gitlab.example.com",
			HttpsPort:   443,
			SecretRef:   &codebaseApi.GitServerSecretRef{Name: "gitlab-secret"},
		},
	}
}

func legacyGitLabServer() *codebaseApi.GitServer {
	return &codebaseApi.GitServer{
		ObjectMeta: metav1.ObjectMeta{Name: "gitlab", Namespace: modeTestNamespace},
		Spec: codebaseApi.GitServerSpec{
			GitProvider:      codebaseApi.GitProviderGitlab,
			GitHost:          "gitlab.example.com",
			GitUser:          "git",
			HttpsPort:        443,
			NameSshKeySecret: "gitlab-secret",
		},
	}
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

func TestPutProject_ServeRequest_GitServerMode(t *testing.T) {
	tests := []struct {
		name       string
		gitServer  *codebaseApi.GitServer
		wantURL    string
		wantConfig gitproviderv2.Config
	}{
		{
			name:      "secretRef: HTTPS with the secret username and token, id_rsa ignored",
			gitServer: secretRefGitLabServer(),
			wantURL:   "https://gitlab.example.com/group/test-app.git",
			wantConfig: gitproviderv2.Config{
				Token:    "tkn",
				Username: "bot",
			},
		},
		{
			name:      "nameSshKeySecret: SSH with gitUser, port 22 without sshPort",
			gitServer: legacyGitLabServer(),
			wantURL:   "git@gitlab.example.com:group/test-app.git",
			wantConfig: gitproviderv2.Config{
				SSHKey:  "ssh-key",
				SSHUser: "git",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(util.WorkDirEnv, t.TempDir())

			codebase := &codebaseApi.Codebase{
				ObjectMeta: metav1.ObjectMeta{Name: "test-app", Namespace: modeTestNamespace},
				Spec: codebaseApi.CodebaseSpec{
					Strategy:      codebaseApi.Create,
					GitServer:     tt.gitServer.Name,
					GitUrlPath:    "/group/test-app",
					DefaultBranch: "main",
					EmptyProject:  true,
				},
			}

			k8sClient := fake.NewClientBuilder().
				WithScheme(modeTestScheme(t)).
				WithObjects(codebase, tt.gitServer, fullGitServerSecret("gitlab-secret")).
				WithStatusSubresource(codebase).
				Build()

			git := gitmocks.NewMockGit(t)
			expectEmptyProject(git)
			expectFirstPush(git, tt.wantURL)

			var gitServerConfigs []gitproviderv2.Config

			gitFactory := func(cfg gitproviderv2.Config) gitproviderv2.Git {
				// The zero Config is the client without credentials for local operations.
				if cfg != (gitproviderv2.Config{}) {
					gitServerConfigs = append(gitServerConfigs, cfg)
				}

				return git
			}

			api := mocks.NewMockGitProjectProvider(t)
			api.EXPECT().ProjectExists(testify.Anything, "https://gitlab.example.com:443", "tkn", "group/test-app").
				Return(false, nil)
			api.EXPECT().
				CreateProject(testify.Anything, "https://gitlab.example.com:443", "tkn", "group/test-app", testify.Anything).
				Return(nil)
			api.EXPECT().
				SetDefaultBranch(testify.Anything, "https://gitlab.example.com:443", "tkn", "group/test-app", "main").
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
				assert.Equal(t, tt.wantConfig, cfg)
			}

			assert.Equal(t, []string{"tkn", "tkn", "tkn"}, apiTokens, "the token is read for each API operation")

			got := &codebaseApi.Codebase{}
			require.NoError(t, k8sClient.Get(context.Background(), client.ObjectKeyFromObject(codebase), got))
			assert.Equal(t, util.ProjectPushedStatus, got.Status.Git)
		})
	}
}

func TestPutProject_ServeRequest_NameSshKeySecretEmptyToken(t *testing.T) {
	t.Setenv(util.WorkDirEnv, t.TempDir())

	codebase := &codebaseApi.Codebase{
		ObjectMeta: metav1.ObjectMeta{Name: "test-app", Namespace: modeTestNamespace},
		Spec: codebaseApi.CodebaseSpec{
			Strategy:      codebaseApi.Create,
			GitServer:     "gitlab",
			GitUrlPath:    "/group/test-app",
			DefaultBranch: "main",
			EmptyProject:  true,
		},
	}
	secret := fullGitServerSecret("gitlab-secret")
	secret.Data[util.GitServerSecretTokenField] = nil

	k8sClient := fake.NewClientBuilder().
		WithScheme(modeTestScheme(t)).
		WithObjects(codebase, legacyGitLabServer(), secret).
		WithStatusSubresource(codebase).
		Build()

	git := gitmocks.NewMockGit(t)
	expectEmptyProject(git)

	h := NewPutProject(
		k8sClient,
		nil,
		func(*codebaseApi.GitServer, string) (gitprovider.GitProjectProvider, error) {
			t.Error("API client built with an empty token")

			return nil, assert.AnError
		},
		func(gitproviderv2.Config) gitproviderv2.Git { return git },
	)

	err := h.ServeRequest(ctrl.LoggerInto(context.Background(), logr.Discard()), codebase)
	require.ErrorContains(t, err, "GitServer secret gitlab-secret has no value for required keys: token")
}

func TestPrepareGitRepository_RefusedGitHostNotPrinted(t *testing.T) {
	t.Setenv(util.WorkDirEnv, t.TempDir())

	gitServer := secretRefGitLabServer()
	gitServer.Spec.GitHost = "http://bot:s3cret@gitlab.example.com"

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
	require.EqualError(t, err,
		"GitServer gitlab: spec.gitHost must be a host name, without a scheme, a path or credentials")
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

	hooks := regexp.MustCompile(`^https://gitlab\.example\.com:443/api/v4/projects/.+/hooks$`)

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
