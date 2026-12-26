package util

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
)

func TestBuildRepoUrl(t *testing.T) {
	t.Parallel()

	type fields struct {
		lang      string
		buildTool string
		specType  string
		framework string
	}

	tests := []struct {
		name   string
		fields fields
		want   string
	}{
		{
			name: "should build the maven java17 template url",
			fields: fields{
				lang:      "Java",
				buildTool: "Maven",
				specType:  "application",
				framework: "java17",
			},
			want: "https://github.com/KubeRocketCI/tmpl-java-maven-java17.git",
		},
		{
			name: "should build the gin template url",
			fields: fields{
				lang:      "Go",
				buildTool: "Go",
				specType:  "application",
				framework: "Gin",
			},
			want: "https://github.com/KubeRocketCI/tmpl-go-go-gin.git",
		},
		{
			name: "should build the doubled name template url",
			fields: fields{
				lang:      "Python",
				buildTool: "Python",
				specType:  "application",
				framework: "FastAPI",
			},
			want: "https://github.com/KubeRocketCI/tmpl-python-python-fastapi.git",
		},
		{
			name: "should build the dotnet 10 template url",
			fields: fields{
				lang:      "CSharp",
				buildTool: "DotNet",
				specType:  "application",
				framework: "dotnet-10.0",
			},
			want: "https://github.com/KubeRocketCI/tmpl-csharp-dotnet-dotnet-10.0.git",
		},
		{
			name: "should build the terraform template url",
			fields: fields{
				lang:      "HCL",
				buildTool: "Terraform",
				specType:  "application",
				framework: "AWS",
			},
			want: "https://github.com/KubeRocketCI/tmpl-hcl-terraform-aws.git",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			spec := &codebaseApi.CodebaseSpec{
				Lang:      tt.fields.lang,
				BuildTool: tt.fields.buildTool,
				Type:      tt.fields.specType,
				Framework: tt.fields.framework,
			}

			got := BuildTemplateRepoUrl(spec)

			assert.Equal(t, tt.want, got)
		})
	}
}

func Test_tryGetRepoUrl(t *testing.T) {
	t.Parallel()

	type args struct {
		spec *codebaseApi.CodebaseSpec
	}

	tests := []struct {
		name    string
		args    args
		want    string
		wantErr require.ErrorAssertionFunc
	}{
		{
			name: "should pass",
			args: args{
				spec: &codebaseApi.CodebaseSpec{
					Repository: &codebaseApi.Repository{
						Url: "test",
					},
				},
			},
			want:    "test",
			wantErr: require.NoError,
		},
		{
			name: "should fail",
			args: args{
				spec: &codebaseApi.CodebaseSpec{},
			},
			want:    "",
			wantErr: require.Error,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := tryGetRepoUrl(tt.args.spec)

			tt.wantErr(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestGetRepoUrl(t *testing.T) {
	t.Parallel()

	type fields struct {
		strategy   codebaseApi.Strategy
		lang       string
		buildTool  string
		framework  string
		repository *codebaseApi.Repository
	}

	tests := []struct {
		name    string
		fields  fields
		want    string
		wantErr require.ErrorAssertionFunc
	}{
		{
			name: "should create",
			fields: fields{
				strategy:   codebaseApi.Create,
				lang:       "java",
				buildTool:  "maven",
				framework:  "java17",
				repository: nil,
			},
			want:    "https://github.com/KubeRocketCI/tmpl-java-maven-java17.git",
			wantErr: require.NoError,
		},
		{
			name: "should clone",
			fields: fields{
				strategy: codebaseApi.Clone,
				repository: &codebaseApi.Repository{
					Url: "link",
				},
			},
			want:    "link",
			wantErr: require.NoError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			codebase := &codebaseApi.Codebase{
				Spec: codebaseApi.CodebaseSpec{
					Strategy:   tt.fields.strategy,
					Lang:       tt.fields.lang,
					BuildTool:  tt.fields.buildTool,
					Framework:  tt.fields.framework,
					Repository: tt.fields.repository,
				},
			}

			got, err := GetRepoUrlForClone(codebase)

			tt.wantErr(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestTrimGitFromURL(t *testing.T) {
	t.Parallel()

	type args struct {
		url string
	}

	tests := []struct {
		name string
		args args
		want string
	}{
		{
			name: "should trim .git",
			args: args{
				url: "some/git/path.git",
			},
			want: "some/git/path",
		},
		{
			name: "should trim all .git from the end",
			args: args{
				url: "some/git/path.git.git.git",
			},
			want: "some/git/path",
		},
		{
			name: "should not trim .gti",
			args: args{
				url: "some/git/path.gti",
			},
			want: "some/git/path.gti",
		},
		{
			name: "should not trim .git from inside the path",
			args: args{
				url: "some/.git/path",
			},
			want: "some/.git/path",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, TrimGitFromURL(tt.args.url))
		})
	}
}

func TestGetHostWithProtocol(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		host string
		want string
	}{
		{
			name: "should add https://",
			host: "github.com",
			want: "https://github.com",
		},
		{
			name: "should not add https://",
			host: "https://github.com",
			want: "https://github.com",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, GetHostWithProtocol(tt.host))
		})
	}
}

func TestSSHHost(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		gitProvider string
		gitHost     string
		want        string
	}{
		{
			name:        "bitbucket cloud maps to ssh host",
			gitProvider: codebaseApi.GitProviderBitbucket,
			gitHost:     "bitbucket.org",
			want:        "ssh.bitbucket.org",
		},
		{
			name:        "bitbucket cloud host is case-insensitive",
			gitProvider: codebaseApi.GitProviderBitbucket,
			gitHost:     "BitBucket.org",
			want:        "ssh.bitbucket.org",
		},
		{
			name:        "ssh.bitbucket.org is kept",
			gitProvider: codebaseApi.GitProviderBitbucket,
			gitHost:     "ssh.bitbucket.org",
			want:        "ssh.bitbucket.org",
		},
		{
			name:        "self-hosted bitbucket is kept",
			gitProvider: codebaseApi.GitProviderBitbucket,
			gitHost:     "bitbucket.example.com",
			want:        "bitbucket.example.com",
		},
		{
			name:        "other provider with bitbucket.org host is kept",
			gitProvider: codebaseApi.GitProviderGithub,
			gitHost:     "bitbucket.org",
			want:        "bitbucket.org",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, SSHHost(tt.gitProvider, tt.gitHost))
		})
	}
}

func TestRedactURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		url          string
		wantUserInfo string
		want         string
	}{
		{
			name: "no user-info",
			url:  "https://git.example.com/o/a.git",
			want: "https://git.example.com/o/a.git",
		},
		{
			name:         "user name and token",
			url:          "https://user:s3cret@git.example.com/o/a.git",
			wantUserInfo: "user:s3cret@",
			want:         "https://git.example.com/o/a.git",
		},
		{
			name:         "slash, space and at sign in the password",
			url:          "http://user:p@/s 3@git.example.com:8443/o/a.git",
			wantUserInfo: "user:p@/s 3@",
			want:         "http://git.example.com:8443/o/a.git",
		},
		{
			name: "no scheme",
			url:  "user@git.example.com:o/a.git",
			want: "user@git.example.com:o/a.git",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.wantUserInfo, URLUserInfo(tt.url))
			assert.Equal(t, tt.want, RedactURL(tt.url))
		})
	}
}

func TestCheckCloneSourceURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		strategy   codebaseApi.Strategy
		repository *codebaseApi.Repository
		wantURL    string
		wantErr    require.ErrorAssertionFunc
	}{
		{
			name:       "https",
			strategy:   codebaseApi.Clone,
			repository: &codebaseApi.Repository{Url: "https://git.example.com/o/a.git"},
			wantURL:    "https://git.example.com/o/a.git",
			wantErr:    require.NoError,
		},
		{
			name:       "ssh",
			strategy:   codebaseApi.Clone,
			repository: &codebaseApi.Repository{Url: "ssh://git.example.com/o/a.git"},
			wantURL:    "ssh://git.example.com/o/a.git",
			wantErr:    require.Error,
		},
		{
			name:       "http",
			strategy:   codebaseApi.Clone,
			repository: &codebaseApi.Repository{Url: "http://git.example.com/o/a.git"},
			wantURL:    "http://git.example.com/o/a.git",
			wantErr:    require.Error,
		},
		{
			name:     "clone without repository",
			strategy: codebaseApi.Clone,
			wantErr:  require.Error,
		},
		{
			name:     "create without repository",
			strategy: codebaseApi.Create,
			wantErr:  require.NoError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			codebase := &codebaseApi.Codebase{
				Spec: codebaseApi.CodebaseSpec{Strategy: tt.strategy, Repository: tt.repository},
			}

			assert.Equal(t, tt.wantURL, CloneSourceURL(codebase))
			tt.wantErr(t, CheckCloneSourceURL(codebase))
		})
	}
}

func TestAddGitToURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		url  string
		want string
	}{
		{
			name: "should add .git",
			url:  "some/git/path",
			want: "some/git/path.git",
		},
		{
			name: "should not add a second .git",
			url:  "some/git/path.git",
			want: "some/git/path.git",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, AddGitToURL(tt.url))
		})
	}
}
