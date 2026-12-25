package v1

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestGitServer_GetSecretNameAndMode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		spec     GitServerSpec
		wantName string
		wantMode GitServerMode
	}{
		{
			name:     "secretRef selects HTTPS",
			spec:     GitServerSpec{SecretRef: &GitServerSecretRef{Name: "app-secret"}},
			wantName: "app-secret",
			wantMode: GitServerModeHTTPS,
		},
		{
			name: "secretRef selects HTTPS when the SSH user and port are set",
			spec: GitServerSpec{
				SecretRef: &GitServerSecretRef{Name: "app-secret"},
				GitUser:   "git",
				SshPort:   22,
			},
			wantName: "app-secret",
			wantMode: GitServerModeHTTPS,
		},
		{
			name: "secretRef wins over nameSshKeySecret",
			spec: GitServerSpec{
				SecretRef:        &GitServerSecretRef{Name: "app-secret"},
				NameSshKeySecret: "ssh-secret",
			},
			wantName: "app-secret",
			wantMode: GitServerModeHTTPS,
		},
		{
			name:     "nameSshKeySecret selects SSH",
			spec:     GitServerSpec{NameSshKeySecret: "ssh-secret", GitUser: "git", SshPort: 22},
			wantName: "ssh-secret",
			wantMode: GitServerModeSSH,
		},
		{
			name:     "nameSshKeySecret selects SSH when the SSH port is not set",
			spec:     GitServerSpec{NameSshKeySecret: "ssh-secret"},
			wantName: "ssh-secret",
			wantMode: GitServerModeSSH,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			gotName, gotMode := (&GitServer{Spec: tt.spec}).GetSecretNameAndMode()

			assert.Equal(t, tt.wantName, gotName)
			assert.Equal(t, tt.wantMode, gotMode)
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
