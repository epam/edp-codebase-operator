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

func httpsGitServer(provider string) *codebaseApi.GitServer {
	return &codebaseApi.GitServer{
		ObjectMeta: metaV1.ObjectMeta{Name: "git-server", Namespace: namespace},
		Spec: codebaseApi.GitServerSpec{
			URL:         "https://git.example.com",
			GitProvider: provider,
			SecretRef:   &codebaseApi.GitServerSecretRef{Name: secretName},
		},
	}
}

func legacyGitServer(provider string) *codebaseApi.GitServer {
	gitServer := httpsGitServer(provider)
	gitServer.Spec.SecretRef = nil
	gitServer.Spec.NameSshKeySecret = secretName
	gitServer.Spec.GitUser = "git"
	gitServer.Spec.SshPort = 22

	return gitServer
}

func TestAccess_SecretRef(t *testing.T) {
	t.Parallel()

	secret := gitServerSecret(map[string]string{
		"token":        "tkn",
		"username":     "bot",
		"secretString": "hook-secret",
	})
	factory := &gitFactory{git: gitmocks.NewMockGit(t)}
	factory.git.(*gitmocks.MockGit).EXPECT().
		ListRemoteBranches(context.Background(), "https://git.example.com/group/app.git").
		Return([]string{"main"}, nil)

	gitServer := httpsGitServer(codebaseApi.GitProviderGitlab)
	gitServer.Spec.NameSshKeySecret = "absent-secret"
	gitServer.Spec.GitUser = "other-user"
	gitServer.Spec.SshPort = 1

	access := gitaccess.NewResolver(newClient(t, secret), factory.new).Resolve(gitServer)

	assert.Equal(t, secretName, access.SecretName())

	for _, gitURLPath := range []string{"/group/app", "group/app"} {
		repoURL, err := access.RepositoryURL(gitURLPath)
		require.NoError(t, err)
		assert.Equal(t, "https://git.example.com/group/app.git", repoURL)
	}

	branches, err := access.Git().ListRemoteBranches(context.Background(), "https://git.example.com/group/app.git")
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

func TestAccess_ReadsSecretForEachOperation(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	k8sClient := newClient(t, gitServerSecret(map[string]string{"token": "first", "username": "bot"}))
	factory := &gitFactory{git: gitmocks.NewMockGit(t)}
	factory.git.(*gitmocks.MockGit).EXPECT().Push(ctx, "/work").Return(nil).Times(2)

	access := gitaccess.NewResolver(k8sClient, factory.new).Resolve(httpsGitServer(codebaseApi.GitProviderGithub))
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
		Resolve(httpsGitServer(codebaseApi.GitProviderGitlab))

	_, err := access.Credentials(ctx)
	require.ErrorContains(t, err, "failed to get GitServer secret git-secret")

	err = access.Git().Push(ctx, "/work")
	require.ErrorContains(t, err, "failed to get GitServer secret git-secret")
	assert.Empty(t, factory.configs)
}

func TestAccess_RefusedGitServer(t *testing.T) {
	t.Parallel()

	const noSecretRef = "GitServer git-server has no secretRef: set spec.secretRef.name, see the GitServer status"

	withURL := func(provider, serverURL string) *codebaseApi.GitServer {
		gitServer := httpsGitServer(provider)
		gitServer.Spec.URL = serverURL

		return gitServer
	}

	noSecretName := legacyGitServer(codebaseApi.GitProviderGerrit)
	noSecretName.Spec.NameSshKeySecret = ""

	tests := []struct {
		name      string
		gitServer *codebaseApi.GitServer
		wantErr   string
	}{
		{
			name:      "credentials",
			gitServer: withURL(codebaseApi.GitProviderGithub, "https://u:p@git.example.com"),
		},
		{
			name:      "other Bitbucket host",
			gitServer: withURL(codebaseApi.GitProviderBitbucket, "https://git.example.com"),
		},
		{
			name:      "no url",
			gitServer: withURL(codebaseApi.GitProviderGithub, ""),
		},
		{
			name:      "legacy GitServer",
			gitServer: legacyGitServer(codebaseApi.GitProviderGitlab),
			wantErr:   noSecretRef,
		},
		{
			name:      "no secret name",
			gitServer: noSecretName,
			wantErr:   noSecretRef,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			wantErr := tt.wantErr
			if wantErr == "" {
				wantErr = tt.gitServer.CheckURL().Error()
			}

			ctx := context.Background()
			factory := &gitFactory{git: gitmocks.NewMockGit(t)}
			secret := gitServerSecret(map[string]string{"token": "tkn", "username": "bot", "secretString": "s"})

			require.EqualError(t, gitaccess.Check(tt.gitServer), wantErr)

			access := gitaccess.NewResolver(newClient(t, secret), factory.new).Resolve(tt.gitServer)
			assert.Empty(t, access.SecretName())

			creds, err := access.Credentials(ctx)
			require.EqualError(t, err, wantErr)
			assert.Empty(t, creds)

			https, err := access.HTTPS(ctx)
			require.EqualError(t, err, wantErr)
			assert.Empty(t, https)

			require.EqualError(t, access.CheckSecret(ctx), wantErr)
			require.EqualError(t, access.Git().Push(ctx, "/work"), wantErr)
			assert.Empty(t, factory.configs)
		})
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
				Resolve(httpsGitServer(codebaseApi.GitProviderGitlab))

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
		Resolve(httpsGitServer(codebaseApi.GitProviderGithub))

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
			gitServer: httpsGitServer(codebaseApi.GitProviderGerrit),
			data:      map[string]string{"token": "tkn", "username": "bot", "secretString": "s"},
			want:      gitaccess.HTTPS{URL: "https://git.example.com", Username: "bot", Token: "tkn"},
		},
		{
			name:      "empty token",
			gitServer: httpsGitServer(codebaseApi.GitProviderGerrit),
			data:      map[string]string{"token": "", "username": "bot"},
			wantErr:   "GitServer secret git-secret has no value for required keys: token",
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
