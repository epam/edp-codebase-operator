package gitaccess_test

import (
	"context"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metaV1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	gitproviderv2 "github.com/epam/edp-codebase-operator/v2/pkg/git"
	"github.com/epam/edp-codebase-operator/v2/pkg/git/gittest"
	gitmocks "github.com/epam/edp-codebase-operator/v2/pkg/git/mocks"
	"github.com/epam/edp-codebase-operator/v2/pkg/gitaccess"
)

const (
	namespace  = "default"
	secretName = "git-secret"
)

type gitFactory struct {
	git     gitproviderv2.Git
	configs []gitproviderv2.Config
}

func (f *gitFactory) new(cfg gitproviderv2.Config) gitproviderv2.Git {
	f.configs = append(f.configs, cfg)

	return f.git
}

func newClient(t *testing.T, objs ...client.Object) client.Client {
	t.Helper()

	scheme := runtime.NewScheme()
	require.NoError(t, corev1.AddToScheme(scheme))
	require.NoError(t, codebaseApi.AddToScheme(scheme))

	return fake.NewClientBuilder().WithScheme(scheme).WithObjects(objs...).Build()
}

func gitServerSecret(data map[string]string) *corev1.Secret {
	secret := &corev1.Secret{
		ObjectMeta: metaV1.ObjectMeta{Name: secretName, Namespace: namespace},
		Data:       map[string][]byte{},
	}

	for k, v := range data {
		secret.Data[k] = []byte(v)
	}

	return secret
}

func httpsGitServer(provider string, httpsPort int32) *codebaseApi.GitServer {
	return &codebaseApi.GitServer{
		ObjectMeta: metaV1.ObjectMeta{Name: "git-server", Namespace: namespace},
		Spec: codebaseApi.GitServerSpec{
			GitHost:     "git.example.com",
			GitProvider: provider,
			HttpsPort:   httpsPort,
			SecretRef:   &codebaseApi.GitServerSecretRef{Name: secretName},
		},
	}
}

func legacyGitServer(provider, host string, sshPort int32) *codebaseApi.GitServer {
	return &codebaseApi.GitServer{
		ObjectMeta: metaV1.ObjectMeta{Name: "git-server", Namespace: namespace},
		Spec: codebaseApi.GitServerSpec{
			GitHost:          host,
			GitProvider:      provider,
			GitUser:          "git",
			HttpsPort:        443,
			SshPort:          sshPort,
			NameSshKeySecret: secretName,
		},
	}
}

func TestAccess_SecretRef(t *testing.T) {
	t.Parallel()

	secret := gitServerSecret(map[string]string{
		"token":        "tkn",
		"username":     "bot",
		"secretString": "hook-secret",
		"id_rsa":       "ssh-key",
	})
	factory := &gitFactory{git: gitmocks.NewMockGit(t)}
	factory.git.(*gitmocks.MockGit).EXPECT().
		ListRemoteBranches(context.Background(), "https://git.example.com/group/app.git").
		Return([]string{"main"}, nil)

	access := gitaccess.NewResolver(newClient(t, secret), factory.new).
		Resolve(httpsGitServer(codebaseApi.GitProviderGitlab, 443))

	assert.Equal(t, codebaseApi.GitServerModeHTTPS, access.Mode())
	assert.Equal(t, secretName, access.SecretName())
	assert.Equal(t, "https://git.example.com/group/app.git", access.RepositoryURL("/group/app"))
	assert.Equal(t, "https://git.example.com/group/app.git", access.RepositoryURL("group/app"))

	branches, err := access.Git().ListRemoteBranches(context.Background(), access.RepositoryURL("group/app"))
	require.NoError(t, err)
	assert.Equal(t, []string{"main"}, branches)
	assert.Equal(t, []gitproviderv2.Config{{
		Token:    "tkn",
		Username: "bot",
	}}, factory.configs)

	creds, err := access.Credentials(context.Background())
	require.NoError(t, err)
	assert.Equal(t, gitaccess.Credentials{Token: "tkn", WebhookSecret: "hook-secret"}, creds)
}

func TestAccess_SecretRef_URLHasPortWhenNot443(t *testing.T) {
	t.Parallel()

	access := gitaccess.NewResolver(newClient(t), (&gitFactory{}).new).
		Resolve(httpsGitServer(codebaseApi.GitProviderGitlab, 8443))

	assert.Equal(t, "https://git.example.com:8443/group/app.git", access.RepositoryURL("group/app"))
}

func TestAccess_LegacyGitServer(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		gitServer *codebaseApi.GitServer
		wantURL   string
		wantSSH   gitaccess.SSH
	}{
		{
			name:      "gitlab without sshPort uses port 22",
			gitServer: legacyGitServer(codebaseApi.GitProviderGitlab, "git.example.com", 0),
			wantURL:   "git@git.example.com:group/app.git",
			wantSSH:   gitaccess.SSH{Host: "git.example.com", Port: 22, User: "git", Key: "ssh-key"},
		},
		{
			name:      "gitlab keeps its sshPort",
			gitServer: legacyGitServer(codebaseApi.GitProviderGitlab, "git.example.com", 2222),
			wantURL:   "git@git.example.com:group/app.git",
			wantSSH:   gitaccess.SSH{Host: "git.example.com", Port: 2222, User: "git", Key: "ssh-key"},
		},
		{
			name:      "bitbucket cloud without sshPort uses port 22 of the SSH host",
			gitServer: legacyGitServer(codebaseApi.GitProviderBitbucket, "bitbucket.org", 0),
			wantURL:   "git@ssh.bitbucket.org:group/app.git",
			wantSSH:   gitaccess.SSH{Host: "ssh.bitbucket.org", Port: 22, User: "git", Key: "ssh-key"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// username is the HTTPS Git user: never the SSH user.
			secret := gitServerSecret(map[string]string{
				"token":        "tkn",
				"username":     "bot",
				"secretString": "hook-secret",
				"id_rsa":       "ssh-key",
			})
			factory := &gitFactory{git: gitmocks.NewMockGit(t)}
			factory.git.(*gitmocks.MockGit).EXPECT().
				ListRemoteBranches(context.Background(), tt.wantURL).
				Return(nil, nil)

			access := gitaccess.NewResolver(newClient(t, secret), factory.new).Resolve(tt.gitServer)

			assert.Equal(t, codebaseApi.GitServerModeSSH, access.Mode())
			assert.Equal(t, secretName, access.SecretName())
			assert.Equal(t, tt.wantURL, access.RepositoryURL("/group/app"))

			_, err := access.Git().ListRemoteBranches(context.Background(), access.RepositoryURL("group/app"))
			require.NoError(t, err)
			assert.Equal(t, []gitproviderv2.Config{{
				SSHKey:  "ssh-key",
				SSHUser: "git",
			}}, factory.configs)

			creds, err := access.Credentials(context.Background())
			require.NoError(t, err)
			assert.Equal(t, gitaccess.Credentials{Token: "tkn", WebhookSecret: "hook-secret", SSH: tt.wantSSH}, creds)
		})
	}
}

func TestAccess_LegacyGitServer_TokenOnlySecretStaysOnSSH(t *testing.T) {
	t.Parallel()

	factory := &gitFactory{git: gitmocks.NewMockGit(t)}
	factory.git.(*gitmocks.MockGit).EXPECT().
		ListRemoteBranches(context.Background(), "git@git.example.com:group/app.git").
		Return(nil, nil)

	access := gitaccess.NewResolver(
		newClient(t, gitServerSecret(map[string]string{"token": "tkn", "username": "bot"})),
		factory.new,
	).Resolve(legacyGitServer(codebaseApi.GitProviderGitlab, "git.example.com", 22))

	assert.Equal(t, "git@git.example.com:group/app.git", access.RepositoryURL("group/app"))

	_, err := access.Git().ListRemoteBranches(context.Background(), access.RepositoryURL("group/app"))
	require.NoError(t, err)
	assert.Empty(t, factory.configs[0].Token)
	assert.Empty(t, factory.configs[0].Username)
}

func TestAccess_ReadsSecretForEachOperation(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	k8sClient := newClient(t, gitServerSecret(map[string]string{"token": "first", "username": "bot"}))
	factory := &gitFactory{git: gitmocks.NewMockGit(t)}
	factory.git.(*gitmocks.MockGit).EXPECT().Push(ctx, "/work").Return(nil).Times(2)

	access := gitaccess.NewResolver(k8sClient, factory.new).Resolve(httpsGitServer(codebaseApi.GitProviderGithub, 443))
	git := access.Git()

	require.NoError(t, git.Push(ctx, "/work"))

	rotated := gitServerSecret(map[string]string{"token": "second", "username": "bot"})
	require.NoError(t, k8sClient.Update(ctx, rotated))

	require.NoError(t, git.Push(ctx, "/work"))

	require.Len(t, factory.configs, 2)
	assert.Equal(t, "first", factory.configs[0].Token)
	assert.Equal(t, "second", factory.configs[1].Token)

	creds, err := access.Credentials(ctx)
	require.NoError(t, err)
	assert.Equal(t, "second", creds.Token)
}

func TestAccess_SecretNotFound(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	factory := &gitFactory{git: gitmocks.NewMockGit(t)}
	access := gitaccess.NewResolver(newClient(t), factory.new).
		Resolve(httpsGitServer(codebaseApi.GitProviderGitlab, 443))

	_, err := access.Credentials(ctx)
	require.ErrorContains(t, err, "failed to get GitServer secret git-secret")

	err = access.Git().Push(ctx, "/work")
	require.ErrorContains(t, err, "failed to get GitServer secret git-secret")
	assert.Empty(t, factory.configs)
}

func TestAccess_NoSecretField(t *testing.T) {
	t.Parallel()

	gitServer := legacyGitServer(codebaseApi.GitProviderGitlab, "git.example.com", 22)
	gitServer.Spec.NameSshKeySecret = ""

	access := gitaccess.NewResolver(newClient(t), gitproviderv2.NewGitProviderFactory).Resolve(gitServer)

	const wantErr = "GitServer git-server has no secretRef"

	require.EqualError(t, access.CheckSecret(context.Background()), wantErr)
	require.EqualError(t, access.Git().Push(context.Background(), "/work"), wantErr)
}

func TestAccess_RefusedGitHost(t *testing.T) {
	t.Parallel()

	const hostNameRule = "GitServer git-server: spec.gitHost must be a host name, without a scheme, a path or credentials"

	tests := []struct {
		name     string
		provider string
		gitHost  string
		wantErr  string
	}{
		{name: "scheme", provider: codebaseApi.GitProviderGitlab, gitHost: "http://git.example.com", wantErr: hostNameRule},
		{name: "path", provider: codebaseApi.GitProviderGerrit, gitHost: "git.example.com/git", wantErr: hostNameRule},
		{name: "credentials", provider: codebaseApi.GitProviderGithub, gitHost: "u:p@git.example.com", wantErr: hostNameRule},
		{
			name:     "other Bitbucket host",
			provider: codebaseApi.GitProviderBitbucket,
			gitHost:  "ssh.bitbucket.org",
			wantErr:  "GitServer git-server: spec.gitHost must be bitbucket.org for Bitbucket",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			factory := &gitFactory{git: gitmocks.NewMockGit(t)}
			secret := gitServerSecret(map[string]string{"token": "tkn", "username": "bot", "secretString": "s"})

			gitServer := httpsGitServer(tt.provider, 443)
			gitServer.Spec.GitHost = tt.gitHost

			access := gitaccess.NewResolver(newClient(t, secret), factory.new).Resolve(gitServer)

			creds, err := access.Credentials(ctx)
			require.EqualError(t, err, tt.wantErr)
			assert.Empty(t, creds)

			https, err := access.HTTPS(ctx)
			require.EqualError(t, err, tt.wantErr)
			assert.Empty(t, https)

			require.EqualError(t, access.CheckSecret(ctx), tt.wantErr)
			require.EqualError(t, access.Git().Push(ctx, "/work"), tt.wantErr)
			assert.Empty(t, factory.configs)
		})
	}
}

func TestCheckGitHost_BitbucketIgnoresCase(t *testing.T) {
	t.Parallel()

	for _, gitHost := range []string{"bitbucket.org", "Bitbucket.org"} {
		require.NoError(t, gitaccess.CheckGitHost(legacyGitServer(codebaseApi.GitProviderBitbucket, gitHost, 22)))
	}
}

func TestAccess_SecretRef_GitFailsWithoutCredentials(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		data    map[string]string
		wantErr string
	}{
		{
			name:    "empty token",
			data:    map[string]string{"token": "", "username": "bot", "secretString": "hook-secret"},
			wantErr: "GitServer secret git-secret has no value for required keys: token",
		},
		{
			name:    "no username",
			data:    map[string]string{"token": "tkn", "secretString": "hook-secret"},
			wantErr: "GitServer secret git-secret has no value for required keys: username",
		},
		{
			name:    "no token, username and secretString",
			data:    map[string]string{},
			wantErr: "GitServer secret git-secret has no value for required keys: token, username",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			factory := &gitFactory{git: gitmocks.NewMockGit(t)}
			access := gitaccess.NewResolver(newClient(t, gitServerSecret(tt.data)), factory.new).
				Resolve(httpsGitServer(codebaseApi.GitProviderGitlab, 443))

			err := access.Git().Push(context.Background(), "/work")
			require.EqualError(t, err, tt.wantErr)
			assert.Empty(t, factory.configs)
		})
	}
}

func TestAccess_PushRepository_ReadsSecretForEachBatch(t *testing.T) {
	ctx := context.Background()
	k8sClient := newClient(t, gitServerSecret(map[string]string{"token": "token-0", "username": "bot"}))

	var pushes atomic.Int32

	token := func() string { return fmt.Sprintf("token-%d", pushes.Load()) }

	srv := gittest.NewServer(t,
		func(r gittest.Request) bool { return r.User == "bot" && r.Token == token() },
		func() {
			pushes.Add(1)

			rotated := gitServerSecret(map[string]string{"token": token(), "username": "bot"})
			assert.NoError(t, k8sClient.Update(ctx, rotated))
		},
	)
	bare := srv.InitBare(t, "group/app.git", "260000")

	dir := filepath.Join(t.TempDir(), "work")
	gittest.Run(t, "init", "--quiet", "-b", "main", dir)
	gittest.Run(t, "-C", dir, "remote", "add", "origin", srv.URL+"/group/app.git")

	for i := range 5 {
		gittest.CommitBlob(t, dir, fmt.Sprintf("c%d", i), 100_000)
	}

	gittest.Run(t, "-C", dir, "branch", "release", "main~1")
	gittest.Run(t, "-C", dir, "tag", "-a", "-m", "v1", "v1")

	access := gitaccess.NewResolver(k8sClient, gitproviderv2.NewGitProviderFactory).
		Resolve(httpsGitServer(codebaseApi.GitProviderGithub, 443))

	_, err := access.PushRepository(ctx, dir, "main")
	require.NoError(t, err)

	assert.Greater(t, pushes.Load(), int32(3))
	assert.Equal(t, gittest.Refs(t, dir), gittest.Refs(t, bare))
}

func TestAccess_HTTPS(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		gitServer *codebaseApi.GitServer
		data      map[string]string
		want      gitaccess.HTTPS
		wantErr   string
	}{
		{
			name:      "gerrit with secretRef",
			gitServer: httpsGitServer(codebaseApi.GitProviderGerrit, 443),
			data:      map[string]string{"token": "tkn", "username": "bot", "secretString": "s", "id_rsa": "ssh-key"},
			want:      gitaccess.HTTPS{URL: "https://git.example.com", Username: "bot", Token: "tkn"},
		},
		{
			name:      "port is not 443",
			gitServer: httpsGitServer(codebaseApi.GitProviderGerrit, 8443),
			data:      map[string]string{"token": "tkn", "username": "bot"},
			want:      gitaccess.HTTPS{URL: "https://git.example.com:8443", Username: "bot", Token: "tkn"},
		},
		{
			name:      "empty token",
			gitServer: httpsGitServer(codebaseApi.GitProviderGerrit, 443),
			data:      map[string]string{"token": "", "username": "bot"},
			wantErr:   "GitServer secret git-secret has no value for required keys: token",
		},
		{
			name:      "nameSshKeySecret",
			gitServer: legacyGitServer(codebaseApi.GitProviderGitlab, "git.example.com", 22),
			data:      map[string]string{"token": "tkn", "username": "bot", "id_rsa": "ssh-key"},
			wantErr:   "GitServer git-server has no secretRef: HTTPS needs it",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := gitaccess.NewResolver(newClient(t, gitServerSecret(tt.data)), (&gitFactory{}).new).
				Resolve(tt.gitServer).
				HTTPS(context.Background())

			if tt.wantErr != "" {
				require.EqualError(t, err, tt.wantErr)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
