package v1

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metaV1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestGitServer_GetSecretName(t *testing.T) {
	t.Parallel()

	const wantErr = "GitServer gitlab has no secretRef: set spec.secretRef.name, see the GitServer status"

	tests := []struct {
		name     string
		spec     GitServerSpec
		wantName string
		wantErr  string
	}{
		{
			name:     "secretRef",
			spec:     GitServerSpec{SecretRef: &GitServerSecretRef{Name: "app-secret"}},
			wantName: "app-secret",
		},
		{
			name: "secretRef and the old fields",
			spec: GitServerSpec{
				SecretRef:        &GitServerSecretRef{Name: "app-secret"},
				NameSshKeySecret: "old-secret",
				GitUser:          "git",
				SshPort:          22,
			},
			wantName: "app-secret",
		},
		{
			name:    "only the old fields",
			spec:    GitServerSpec{NameSshKeySecret: "old-secret", GitUser: "git", SshPort: 22},
			wantErr: wantErr,
		},
		{
			name:    "no secret name",
			wantErr: wantErr,
		},
		{
			name:    "secretRef with an empty name",
			spec:    GitServerSpec{SecretRef: &GitServerSecretRef{}},
			wantErr: wantErr,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			gitServer := &GitServer{ObjectMeta: metaV1.ObjectMeta{Name: "gitlab"}, Spec: tt.spec}

			got, err := gitServer.GetSecretName()

			assert.Equal(t, tt.wantName, got)

			if tt.wantErr != "" {
				require.EqualError(t, err, tt.wantErr)

				return
			}

			require.NoError(t, err)
		})
	}
}

type gitServerURLCase struct {
	Name        string `json:"name"`
	URL         string `json:"url"`
	GitProvider string `json:"gitProvider"`
	Refused     bool   `json:"refused"`
}

// The CRD rule is tested with the same cases in pkg/webhook.
func gitServerURLCases(t *testing.T) []gitServerURLCase {
	t.Helper()

	data, err := os.ReadFile(filepath.Join("testdata", "gitserver_urls.json"))
	require.NoError(t, err)

	var cases []gitServerURLCase
	require.NoError(t, json.Unmarshal(data, &cases))
	require.NotEmpty(t, cases)

	return cases
}

func gitServerWithURL(provider, serverURL string) *GitServer {
	return &GitServer{
		ObjectMeta: metaV1.ObjectMeta{Name: "git-server"},
		Spec:       GitServerSpec{GitProvider: provider, URL: serverURL},
	}
}

func TestGitServer_URLCases(t *testing.T) {
	t.Parallel()

	for _, tt := range gitServerURLCases(t) {
		t.Run(tt.Name, func(t *testing.T) {
			t.Parallel()

			gitServer := gitServerWithURL(tt.GitProvider, tt.URL)

			checkErr := gitServer.CheckURL()
			serverURL, serverErr := gitServer.GetHTTPSURL()
			repositoryURL, repositoryErr := gitServer.GetHTTPSRepositoryURL("/o/r")
			apiURL, apiErr := gitServer.GetAPIURL()

			if tt.Refused {
				require.Error(t, checkErr)

				for _, err := range []error{serverErr, repositoryErr, apiErr} {
					require.EqualError(t, err, checkErr.Error())
				}

				assert.Empty(t, serverURL+repositoryURL+apiURL)

				return
			}

			for _, err := range []error{checkErr, serverErr, repositoryErr, apiErr} {
				require.NoError(t, err)
			}

			assert.Equal(t, tt.URL, serverURL)
			assert.Equal(t, tt.URL+"/o/r.git", repositoryURL)
		})
	}
}

func TestGitServer_CheckURL_Error(t *testing.T) {
	t.Parallel()

	const (
		formRule = "GitServer git-server: spec.url must be https://host or https://host:port, " +
			"with a host that is a DNS name in lower case with at least one letter, an IPv4 address or an IPv6 address in brackets, " +
			"a port from 1 to 65535 that is not 443, and no credentials, path, final slash, query or fragment"
		bitbucketRule = "GitServer git-server: spec.url must be https://bitbucket.org for Bitbucket"
	)

	tests := []struct {
		name     string
		provider string
		url      string
		wantErr  string
	}{
		{
			name:     "empty",
			provider: GitProviderGitlab,
			wantErr: "GitServer git-server has no url: set spec.url, " +
				"for example https://git.example.com or https://git.example.com:8443",
		},
		{
			name:     "refused by the URL parser",
			provider: GitProviderGitlab,
			url:      "https://bot:s3cret@git example.com",
			wantErr:  formRule,
		},
		{
			name:     "accepted by the URL parser, with credentials",
			provider: GitProviderGitlab,
			url:      "https://bot:s3cret@git.example.com",
			wantErr:  formRule,
		},
		{name: "bitbucket, empty", provider: GitProviderBitbucket, wantErr: bitbucketRule},
		{
			name:     "bitbucket, credentials",
			provider: GitProviderBitbucket,
			url:      "https://bot:s3cret@bitbucket.org",
			wantErr:  bitbucketRule,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			require.EqualError(t, gitServerWithURL(tt.provider, tt.url).CheckURL(), tt.wantErr)
		})
	}
}

func TestGitServer_OldAddressFieldsAreNotUsed(t *testing.T) {
	t.Parallel()

	gitServer := &GitServer{Spec: GitServerSpec{
		GitProvider: GitProviderGitlab,
		GitHost:     "old.example.com",
		HttpsPort:   9443,
	}}

	require.ErrorContains(t, gitServer.CheckURL(), "set spec.url")

	gitServer.Spec.URL = "https://git.example.com:8443"

	got, err := gitServer.GetHTTPSURL()
	require.NoError(t, err)
	assert.Equal(t, "https://git.example.com:8443", got)
}

func TestGitServer_GetHTTPSRepositoryURL(t *testing.T) {
	t.Parallel()

	for gitURLPath, want := range map[string]string{
		"/company/api-app":      "https://git.example.com:8443/company/api-app.git",
		"company/api-app":       "https://git.example.com:8443/company/api-app.git",
		"/company/team/api-app": "https://git.example.com:8443/company/team/api-app.git",
	} {
		t.Run(gitURLPath, func(t *testing.T) {
			t.Parallel()

			got, err := gitServerWithURL(GitProviderGitlab, "https://git.example.com:8443").GetHTTPSRepositoryURL(gitURLPath)
			require.NoError(t, err)
			assert.Equal(t, want, got)
		})
	}
}

func TestGitServer_GetAPIURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		provider string
		url      string
		want     string
	}{
		{
			name:     "github.com",
			provider: GitProviderGithub,
			url:      "https://github.com",
			want:     "https://api.github.com",
		},
		{
			name:     "GitHub Enterprise",
			provider: GitProviderGithub,
			url:      "https://company.github.com",
			want:     "https://company.github.com/api/v3",
		},
		{
			name:     "GitHub Enterprise with a port",
			provider: GitProviderGithub,
			url:      "https://company.github.com:8443",
			want:     "https://company.github.com:8443/api/v3",
		},
		{
			name:     "GitLab",
			provider: GitProviderGitlab,
			url:      "https://gitlab.com",
			want:     "https://gitlab.com",
		},
		{
			name:     "GitLab with a port",
			provider: GitProviderGitlab,
			url:      "https://[2001:db8::1]:8443",
			want:     "https://[2001:db8::1]:8443",
		},
		{
			name:     "Gerrit with a port",
			provider: GitProviderGerrit,
			url:      "https://gerrit.example.com:8443",
			want:     "https://gerrit.example.com:8443",
		},
		{
			name:     "Bitbucket",
			provider: GitProviderBitbucket,
			url:      "https://bitbucket.org",
			want:     "https://api.bitbucket.org/2.0",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := gitServerWithURL(tt.provider, tt.url).GetAPIURL()
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
