// nolint:dupl // Duplicate test setup is acceptable in tests for readability
package gitprovider

import (
	"context"
	"io"
	"net/http"
	"regexp"
	"testing"

	"github.com/go-resty/resty/v2"
	"github.com/jarcoal/httpmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGitHubClient_CreateWebHook(t *testing.T) {
	fakeUrlRegexp := regexp.MustCompile(`.*`)
	restyClient := resty.New()
	httpmock.ActivateNonDefault(restyClient.GetClient())

	defer httpmock.DeactivateAndReset()

	tests := []struct {
		name        string
		projectID   string
		respStatus  int
		resBody     map[string]interface{}
		want        *WebHook
		wantErr     require.ErrorAssertionFunc
		errContains string
	}{
		{
			name:       "success",
			projectID:  "owner/repo",
			respStatus: http.StatusCreated,
			resBody:    map[string]interface{}{"id": 1, "config": map[string]string{"url": "https://example.com"}},
			want:       &WebHook{ID: "1", URL: "https://example.com"},
			wantErr:    require.NoError,
		},
		{
			name:        "response failure",
			projectID:   "owner/repo",
			respStatus:  http.StatusBadRequest,
			resBody:     map[string]interface{}{"message": "bad request"},
			wantErr:     require.Error,
			errContains: "failed to create GitHub web hook",
		},
		{
			name:        "invalid projectID",
			projectID:   "owner-repo",
			respStatus:  http.StatusOK,
			resBody:     map[string]interface{}{"id": 1, "config": map[string]string{"url": "https://example.com"}},
			wantErr:     require.Error,
			errContains: "invalid project ID",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			httpmock.Reset()

			responder, err := httpmock.NewJsonResponder(tt.respStatus, tt.resBody)
			require.NoError(t, err)
			httpmock.RegisterRegexpResponder(http.MethodPost, fakeUrlRegexp, responder)

			c := NewGitHubClient(restyClient)

			got, err := c.CreateWebHook(context.Background(), "url", "token", tt.projectID, "secret", "webHookURL", false)

			tt.wantErr(t, err)

			if tt.errContains != "" {
				assert.Contains(t, err.Error(), tt.errContains)
			}

			assert.Equal(t, tt.want, got)
		})
	}
}

func TestGitHubClient_GetWebHook(t *testing.T) {
	restyClient := resty.New()
	httpmock.ActivateNonDefault(restyClient.GetClient())

	defer httpmock.DeactivateAndReset()

	fakeUrlRegexp := regexp.MustCompile(`.*`)

	tests := []struct {
		name        string
		projectID   string
		respStatus  int
		resBody     map[string]interface{}
		want        *WebHook
		wantErr     require.ErrorAssertionFunc
		errIs       error
		errContains string
	}{
		{
			name:       "success",
			projectID:  "owner/repo",
			respStatus: http.StatusOK,
			resBody:    map[string]interface{}{"id": 1, "config": map[string]string{"url": "https://example.com"}},
			want:       &WebHook{ID: "1", URL: "https://example.com"},
			wantErr:    require.NoError,
		},
		{
			name:        "invalid project ID",
			projectID:   "owner-repo",
			respStatus:  http.StatusOK,
			resBody:     map[string]interface{}{"id": 1, "config": map[string]string{"url": "https://example.com"}},
			wantErr:     require.Error,
			errContains: "invalid project ID",
		},
		{
			name:        "not found",
			projectID:   "owner/repo",
			respStatus:  http.StatusNotFound,
			resBody:     map[string]interface{}{"message": "not found"},
			wantErr:     require.Error,
			errIs:       ErrWebHookNotFound,
			errContains: "webhook not found",
		},
		{
			name:        "response failure",
			projectID:   "owner/repo",
			respStatus:  http.StatusBadRequest,
			resBody:     map[string]interface{}{"message": "bad request"},
			wantErr:     require.Error,
			errContains: "failed to get GitHub web hook",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			httpmock.Reset()

			responder, err := httpmock.NewJsonResponder(tt.respStatus, tt.resBody)
			require.NoError(t, err)
			httpmock.RegisterRegexpResponder(http.MethodGet, fakeUrlRegexp, responder)

			c := NewGitHubClient(restyClient)

			got, err := c.GetWebHook(context.Background(), "url", "token", tt.projectID, "999")

			tt.wantErr(t, err)

			if tt.errIs != nil {
				assert.ErrorIs(t, err, tt.errIs)
			}

			if tt.errContains != "" {
				assert.Contains(t, err.Error(), tt.errContains)
			}

			assert.Equal(t, tt.want, got)
		})
	}
}

func TestGitHubClient_DeleteWebHook(t *testing.T) {
	fakeUrlRegexp := regexp.MustCompile(`.*`)
	restyClient := resty.New()
	httpmock.ActivateNonDefault(restyClient.GetClient())

	defer httpmock.DeactivateAndReset()

	tests := []struct {
		name        string
		projectID   string
		respStatus  int
		wantErr     require.ErrorAssertionFunc
		errIs       error
		errContains string
	}{
		{
			name:       "success",
			projectID:  "owner/repo",
			respStatus: http.StatusOK,
			wantErr:    require.NoError,
		},
		{
			name:        "not found",
			projectID:   "owner/repo",
			respStatus:  http.StatusNotFound,
			wantErr:     require.Error,
			errIs:       ErrWebHookNotFound,
			errContains: "not found",
		},
		{
			name:        "failure",
			projectID:   "owner/repo",
			respStatus:  http.StatusBadRequest,
			wantErr:     require.Error,
			errContains: "failed to delete GitHub web hook",
		},
		{
			name:        "invalid project ID",
			projectID:   "owner-repo",
			respStatus:  http.StatusOK,
			wantErr:     require.Error,
			errContains: "invalid project ID",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			httpmock.Reset()

			responder := httpmock.NewStringResponder(tt.respStatus, "")
			httpmock.RegisterRegexpResponder(http.MethodDelete, fakeUrlRegexp, responder)

			c := NewGitHubClient(restyClient)

			err := c.DeleteWebHook(context.Background(), "url", "token", tt.projectID, "999")

			tt.wantErr(t, err)

			if tt.errIs != nil {
				assert.ErrorIs(t, err, tt.errIs)
			}

			if tt.errContains != "" {
				assert.Contains(t, err.Error(), tt.errContains)
			}
		})
	}
}

func TestGitHubClient_GetWebHooks(t *testing.T) {
	restyClient := resty.New()
	httpmock.ActivateNonDefault(restyClient.GetClient())

	defer httpmock.DeactivateAndReset()

	fakeUrlRegexp := regexp.MustCompile(`.*`)

	tests := []struct {
		name        string
		projectID   string
		respStatus  int
		resBody     interface{}
		want        []*WebHook
		wantErr     require.ErrorAssertionFunc
		errIs       error
		errContains string
	}{
		{
			name:       "success",
			projectID:  "owner/repo",
			respStatus: http.StatusOK,
			resBody:    []map[string]interface{}{{"id": 1, "config": map[string]string{"url": "https://example.com"}}},
			want:       []*WebHook{{ID: "1", URL: "https://example.com"}},
			wantErr:    require.NoError,
		},
		{
			name:        "invalid project ID",
			projectID:   "owner-repo",
			respStatus:  http.StatusOK,
			resBody:     []map[string]interface{}{{"id": 1, "config": map[string]string{"url": "https://example.com"}}},
			wantErr:     require.Error,
			errContains: "invalid project ID",
		},
		{
			name:       "empty response",
			projectID:  "owner/repo",
			respStatus: http.StatusOK,
			resBody:    []map[string]interface{}{},
			want:       []*WebHook{},
			wantErr:    require.NoError,
		},
		{
			name:        "response failure",
			projectID:   "owner/repo",
			respStatus:  http.StatusBadRequest,
			resBody:     map[string]interface{}{"message": "bad request"},
			wantErr:     require.Error,
			errContains: "failed to get GitHub web hooks",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			httpmock.Reset()

			responder, err := httpmock.NewJsonResponder(tt.respStatus, tt.resBody)
			require.NoError(t, err)
			httpmock.RegisterRegexpResponder(http.MethodGet, fakeUrlRegexp, responder)

			c := NewGitHubClient(restyClient)

			got, err := c.GetWebHooks(context.Background(), "url", "token", tt.projectID)

			tt.wantErr(t, err)

			if tt.errIs != nil {
				assert.ErrorIs(t, err, tt.errIs)
			}

			if tt.errContains != "" {
				assert.Contains(t, err.Error(), tt.errContains)
			}

			assert.Equal(t, tt.want, got)
		})
	}
}

func TestGitHubClient_CreateWebHookIfNotExists(t *testing.T) {
	fakeUrlRegexp := regexp.MustCompile(`.*`)
	restyClient := resty.New()
	httpmock.ActivateNonDefault(restyClient.GetClient())

	defer httpmock.DeactivateAndReset()

	tests := []struct {
		name           string
		projectID      string
		webHookURL     string
		GETRespStatus  int
		GETResBody     interface{}
		POSTRespStatus int
		POSTResBody    interface{}
		want           *WebHook
		wantErr        require.ErrorAssertionFunc
		errContains    string
	}{
		{
			name:           "success - create new web hook",
			projectID:      "owner/repo",
			GETRespStatus:  http.StatusOK,
			GETResBody:     []map[string]interface{}{},
			POSTRespStatus: http.StatusCreated,
			POSTResBody:    map[string]interface{}{"id": 1, "config": map[string]string{"url": "https://example.com"}},
			want:           &WebHook{ID: "1", URL: "https://example.com"},
			wantErr:        require.NoError,
		},
		{
			name:           "success - use already existing web hook",
			projectID:      "owner/repo",
			webHookURL:     "https://example.com",
			GETRespStatus:  http.StatusOK,
			GETResBody:     []map[string]interface{}{{"id": 1, "config": map[string]string{"url": "https://example.com"}}},
			POSTRespStatus: http.StatusCreated,
			POSTResBody:    map[string]interface{}{"id": 2, "config": map[string]string{"url": "https://example.com"}},
			want:           &WebHook{ID: "1", URL: "https://example.com"},
			wantErr:        require.NoError,
		},
		{
			name:           "success - create new web hook with different URL",
			projectID:      "owner/repo",
			webHookURL:     "https://example.com",
			GETRespStatus:  http.StatusOK,
			GETResBody:     []map[string]interface{}{{"id": 2, "config": map[string]string{"url": "https://provider.com"}}},
			POSTRespStatus: http.StatusCreated,
			POSTResBody:    map[string]interface{}{"id": 1, "config": map[string]string{"url": "https://example.com"}},
			want:           &WebHook{ID: "1", URL: "https://example.com"},
			wantErr:        require.NoError,
		},
		{
			name:          "get webhooks response failure",
			projectID:     "owner/repo",
			GETRespStatus: http.StatusBadRequest,
			GETResBody:    map[string]interface{}{"message": "bad request"},
			wantErr:       require.Error,
			errContains:   "failed to get GitHub web hooks",
		},
		{
			name:           "create webhooks response failure",
			projectID:      "owner/repo",
			GETRespStatus:  http.StatusOK,
			GETResBody:     []map[string]interface{}{},
			POSTRespStatus: http.StatusBadRequest,
			POSTResBody:    map[string]interface{}{"message": "bad request"},
			wantErr:        require.Error,
		},
		{
			name:        "invalid projectID",
			projectID:   "owner-repo",
			wantErr:     require.Error,
			errContains: "invalid project ID",
		},
	}

	runCreateWebHookIfNotExistsTest := func(
		t *testing.T,
		client *GitHubClient,
		tt struct {
			name           string
			projectID      string
			webHookURL     string
			GETRespStatus  int
			GETResBody     interface{}
			POSTRespStatus int
			POSTResBody    interface{}
			want           *WebHook
			wantErr        require.ErrorAssertionFunc
			errContains    string
		},
	) {
		httpmock.Reset()

		GETResponder, err := httpmock.NewJsonResponder(tt.GETRespStatus, tt.GETResBody)
		require.NoError(t, err)
		httpmock.RegisterRegexpResponder(http.MethodGet, fakeUrlRegexp, GETResponder)

		POSTResponder, err := httpmock.NewJsonResponder(tt.POSTRespStatus, tt.POSTResBody)
		require.NoError(t, err)
		httpmock.RegisterRegexpResponder(http.MethodPost, fakeUrlRegexp, POSTResponder)

		got, err := client.CreateWebHookIfNotExists(
			context.Background(),
			"url",
			"token",
			tt.projectID,
			"secret",
			tt.webHookURL,
			false,
		)

		tt.wantErr(t, err)

		if tt.errContains != "" {
			assert.Contains(t, err.Error(), tt.errContains)
		}

		assert.Equal(t, tt.want, got)
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewGitHubClient(restyClient)
			runCreateWebHookIfNotExistsTest(t, c, tt)
		})
	}
}

func TestGitHubClient_CreateProject(t *testing.T) {
	const createURL = "https://api.github.com/orgs/owner/repos"

	tests := []struct {
		name      string
		projectID string
		status    int
		wantCalls int
		wantErr   string
	}{
		{
			name:      "create in the organization",
			projectID: "owner/repo",
			status:    http.StatusCreated,
			wantCalls: 1,
		},
		{
			name:      "owner is not an organization the App can use",
			projectID: "owner/repo",
			status:    http.StatusNotFound,
			wantCalls: 1 + retryCount,
			wantErr: "failed to create GitHub repository owner/repo: the owner is not an organization the App can use; " +
				"create the repository first or use the import strategy",
		},
		{
			name:      "response failure",
			projectID: "owner/repo",
			status:    http.StatusUnprocessableEntity,
			wantCalls: 1 + retryCount,
			wantErr:   "failed to create GitHub repository owner/repo",
		},
		{
			name:      "invalid projectID",
			projectID: "owner-repo",
			wantErr:   "invalid project ID",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			restyClient := resty.New()
			httpmock.ActivateNonDefault(restyClient.GetClient())

			defer httpmock.DeactivateAndReset()

			var gotAuth, gotBody string

			// Only the organization create call is registered: any other request fails the test.
			httpmock.RegisterResponder(http.MethodPost, createURL, func(req *http.Request) (*http.Response, error) {
				body, err := io.ReadAll(req.Body)
				if err != nil {
					return nil, err
				}

				gotAuth, gotBody = req.Header.Get("Authorization"), string(body)

				return httpmock.NewJsonResponse(tt.status, map[string]any{"message": "response"})
			})

			err := NewGitHubClient(restyClient).CreateProject(
				context.Background(),
				"https://api.github.com",
				"installation-token",
				tt.projectID,
				RepositorySettings{IsPrivate: true},
			)

			assert.Equal(t, tt.wantCalls, httpmock.GetTotalCallCount())

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}

			require.NoError(t, err)
			assert.Equal(t, "Bearer installation-token", gotAuth)
			assert.JSONEq(t, `{"name":"repo","private":true}`, gotBody)
		})
	}
}

func TestGitHubClient_ProjectExists(t *testing.T) {
	fakeUrlRegexp := regexp.MustCompile(`.*`)
	restyClient := resty.New()
	httpmock.ActivateNonDefault(restyClient.GetClient())

	defer httpmock.DeactivateAndReset()

	tests := []struct {
		name          string
		projectID     string
		GETRespStatus int
		GETResBody    interface{}
		want          bool
		wantErr       require.ErrorAssertionFunc
	}{
		{
			name:          "success - project exists",
			projectID:     "owner/repo",
			GETRespStatus: http.StatusOK,
			GETResBody:    []map[string]interface{}{{"id": 1}},
			want:          true,
			wantErr:       require.NoError,
		},
		{
			name:          "success - project doesn't exist",
			projectID:     "owner/repo",
			GETRespStatus: http.StatusNotFound,
			GETResBody:    []map[string]interface{}{},
			want:          false,
			wantErr:       require.NoError,
		},
		{
			name:          "response failure",
			projectID:     "owner/repo",
			GETRespStatus: http.StatusBadRequest,
			GETResBody:    map[string]interface{}{"message": "bad request"},
			wantErr:       require.Error,
		},
		{
			name:          "invalid projectID",
			projectID:     "owner-repo",
			GETRespStatus: http.StatusOK,
			GETResBody:    []map[string]interface{}{{"id": 1}},
			wantErr:       require.Error,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			httpmock.Reset()

			GETResponder, err := httpmock.NewJsonResponder(tt.GETRespStatus, tt.GETResBody)
			require.NoError(t, err)
			httpmock.RegisterRegexpResponder(http.MethodGet, fakeUrlRegexp, GETResponder)

			c := NewGitHubClient(restyClient)
			got, err := c.ProjectExists(context.Background(), "url", "token", tt.projectID)
			tt.wantErr(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestGitHubClient_SetDefaultBranch(t *testing.T) {
	fakeUrlRegexp := regexp.MustCompile(`.*`)
	restyClient := resty.New()
	httpmock.ActivateNonDefault(restyClient.GetClient())

	defer httpmock.DeactivateAndReset()

	tests := []struct {
		name       string
		projectID  string
		respStatus int
		wantErr    require.ErrorAssertionFunc
	}{
		{
			name:       "successfully set default branch",
			projectID:  "owner/repo",
			respStatus: http.StatusOK,
			wantErr:    require.NoError,
		},
		{
			name:       "response failure",
			projectID:  "owner/repo",
			respStatus: http.StatusBadRequest,
			wantErr: func(t require.TestingT, err error, i ...interface{}) {
				require.Error(t, err)
				assert.Contains(t, err.Error(), "failed to set GitHub default branch")
			},
		},
		{
			name:       "invalid projectID",
			projectID:  "owner-repo",
			respStatus: http.StatusOK,
			wantErr: func(t require.TestingT, err error, i ...interface{}) {
				require.Error(t, err)
				assert.Contains(t, err.Error(), "invalid project ID")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			httpmock.Reset()

			GETResponder, err := httpmock.NewJsonResponder(tt.respStatus, map[string]string{})
			require.NoError(t, err)
			httpmock.RegisterRegexpResponder(http.MethodPatch, fakeUrlRegexp, GETResponder)

			c := NewGitHubClient(restyClient)
			err = c.SetDefaultBranch(context.Background(), "url", "token", tt.projectID, "main")
			tt.wantErr(t, err)
		})
	}
}
