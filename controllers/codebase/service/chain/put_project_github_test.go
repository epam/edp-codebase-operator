package chain

import (
	"context"
	"io"
	"net/http"
	"testing"

	"github.com/go-logr/logr"
	"github.com/go-resty/resty/v2"
	"github.com/jarcoal/httpmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	gerritMocks "github.com/epam/edp-codebase-operator/v2/pkg/gerrit/mocks"
	gitproviderv2 "github.com/epam/edp-codebase-operator/v2/pkg/git"
	gitmocks "github.com/epam/edp-codebase-operator/v2/pkg/git/mocks"
	"github.com/epam/edp-codebase-operator/v2/pkg/gitprovider"
	"github.com/epam/edp-codebase-operator/v2/pkg/util"
)

func gitHubAppServer() *codebaseApi.GitServer {
	return &codebaseApi.GitServer{
		ObjectMeta: metav1.ObjectMeta{Name: "github", Namespace: modeTestNamespace},
		Spec: codebaseApi.GitServerSpec{
			GitProvider: codebaseApi.GitProviderGithub,
			GitHost:     "github.com",
			HttpsPort:   443,
			SecretRef:   &codebaseApi.GitServerSecretRef{Name: "github-app"},
		},
	}
}

func TestPutProject_ServeRequest_GitHubApp(t *testing.T) {
	const (
		repoAPI = "https://api.github.com/repos/my-org/test-app"
		orgAPI  = "https://api.github.com/orgs/my-org/repos"
		repoURL = "https://github.com/my-org/test-app.git"
	)

	tests := []struct {
		name         string
		repoStatus   int
		createStatus int
		wantCalls    []string
		wantErr      string
	}{
		{
			name:         "absent repository: create in the organization",
			repoStatus:   http.StatusNotFound,
			createStatus: http.StatusCreated,
			wantCalls:    []string{"GET " + repoAPI, "POST " + orgAPI, "PATCH " + repoAPI},
		},
		{
			name:       "existing repository: used as is",
			repoStatus: http.StatusOK,
			wantCalls:  []string{"GET " + repoAPI, "PATCH " + repoAPI},
		},
		{
			name:         "owner is not an organization the App can use",
			repoStatus:   http.StatusNotFound,
			createStatus: http.StatusNotFound,
			wantCalls:    []string{"GET " + repoAPI, "POST " + orgAPI},
			wantErr: "the owner is not an organization the App can use; " +
				"create the repository first or use the import strategy",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(util.WorkDirEnv, t.TempDir())

			restyClient := resty.New()
			httpmock.ActivateNonDefault(restyClient.GetClient())

			defer httpmock.DeactivateAndReset()

			// Any request without a responder fails the step.
			respond := func(method, url string, status int) {
				httpmock.RegisterResponder(method, url, func(req *http.Request) (*http.Response, error) {
					assert.Equal(t, "Bearer tkn", req.Header.Get("Authorization"), "%s %s", method, url)

					return httpmock.NewJsonResponse(status, map[string]any{})
				})
			}

			respond(http.MethodGet, repoAPI, tt.repoStatus)
			respond(http.MethodPatch, repoAPI, http.StatusOK)

			if tt.createStatus != 0 {
				respond(http.MethodPost, orgAPI, tt.createStatus)
			}

			gitServer := gitHubAppServer()
			codebase := &codebaseApi.Codebase{
				ObjectMeta: metav1.ObjectMeta{Name: "test-app", Namespace: modeTestNamespace},
				Spec: codebaseApi.CodebaseSpec{
					Strategy:      codebaseApi.Create,
					GitServer:     gitServer.Name,
					GitUrlPath:    "/my-org/test-app",
					DefaultBranch: "main",
					EmptyProject:  true,
				},
			}

			k8sClient := fake.NewClientBuilder().
				WithScheme(modeTestScheme(t)).
				WithObjects(codebase, gitServer, fullGitServerSecret("github-app")).
				WithStatusSubresource(codebase).
				Build()

			git := gitmocks.NewMockGit(t)
			expectEmptyProject(git)

			if tt.wantErr == "" {
				expectFirstPush(git, repoURL)
			}

			apiFactory := func(gs *codebaseApi.GitServer, token string) (gitprovider.GitProjectProvider, error) {
				return gitprovider.NewProvider(gs, restyClient, token)
			}
			gitFactory := func(gitproviderv2.Config) gitproviderv2.Git { return git }

			err := NewPutProject(k8sClient, gerritMocks.NewMockClient(t), nil, apiFactory, gitFactory).
				ServeRequest(ctrl.LoggerInto(context.Background(), logr.Discard()), codebase)

			calls := httpmock.GetCallCountInfo()
			for _, call := range tt.wantCalls {
				assert.NotZero(t, calls[call], call)
			}

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				assert.Contains(t, codebase.Status.DetailedMessage, tt.wantErr)
				assert.Equal(t, util.StatusFailed, codebase.Status.Status)

				return
			}

			require.NoError(t, err)

			got := &codebaseApi.Codebase{}
			require.NoError(t, k8sClient.Get(context.Background(), client.ObjectKeyFromObject(codebase), got))
			assert.Equal(t, util.ProjectPushedStatus, got.Status.Git)
		})
	}
}

func TestPutWebHook_ServeRequest_GitHubApp(t *testing.T) {
	const hooksAPI = "https://api.github.com/repos/my-org/test-app/hooks"

	restyClient := resty.New()
	httpmock.ActivateNonDefault(restyClient.GetClient())

	defer httpmock.DeactivateAndReset()

	gitServer := gitHubAppServer()
	gitServer.Spec.WebhookUrl = "https://hooks.example.com"

	codebase := &codebaseApi.Codebase{
		ObjectMeta: metav1.ObjectMeta{Name: "test-app", Namespace: modeTestNamespace},
		Spec: codebaseApi.CodebaseSpec{
			GitServer:  gitServer.Name,
			GitUrlPath: "/my-org/test-app",
			CiTool:     util.CITekton,
		},
	}

	k8sClient := fake.NewClientBuilder().
		WithScheme(modeTestScheme(t)).
		WithObjects(codebase, gitServer, fullGitServerSecret("github-app")).
		WithStatusSubresource(codebase).
		Build()

	httpmock.RegisterResponder(http.MethodGet, hooksAPI, httpmock.NewStringResponder(http.StatusOK, "[]"))

	var gotAuth, gotBody string

	httpmock.RegisterResponder(http.MethodPost, hooksAPI, func(req *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}

		gotAuth, gotBody = req.Header.Get("Authorization"), string(body)

		return httpmock.NewJsonResponse(http.StatusCreated, map[string]any{"id": 7})
	})

	require.NoError(t, NewPutWebHook(k8sClient, restyClient).
		ServeRequest(ctrl.LoggerInto(context.Background(), logr.Discard()), codebase))

	assert.Equal(t, "Bearer tkn", gotAuth)
	assert.Contains(t, gotBody, `"secret":"hook-secret"`)
	assert.Equal(t, "7", codebase.Status.WebHookRef)
}
