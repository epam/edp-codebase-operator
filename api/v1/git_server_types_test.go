package v1

import (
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

func TestGitServer_GetHTTPSRepositoryURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		httpsPort  int32
		gitURLPath string
		want       string
	}{
		{
			name:       "port 443 is omitted",
			httpsPort:  443,
			gitURLPath: "/company/api-app",
			want:       "https://git.example.com/company/api-app.git",
		},
		{
			name:       "another port is kept",
			httpsPort:  8443,
			gitURLPath: "/company/api-app",
			want:       "https://git.example.com:8443/company/api-app.git",
		},
		{
			name:       "no port",
			gitURLPath: "/company/api-app",
			want:       "https://git.example.com/company/api-app.git",
		},
		{
			name:       "project ID without the leading slash",
			httpsPort:  443,
			gitURLPath: "company/api-app",
			want:       "https://git.example.com/company/api-app.git",
		},
		{
			name:       "nested groups",
			httpsPort:  443,
			gitURLPath: "/company/team/api-app",
			want:       "https://git.example.com/company/team/api-app.git",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			gitServer := &GitServer{Spec: GitServerSpec{GitHost: "git.example.com", HttpsPort: tt.httpsPort}}

			assert.Equal(t, tt.want, gitServer.GetHTTPSRepositoryURL(tt.gitURLPath))
		})
	}
}
