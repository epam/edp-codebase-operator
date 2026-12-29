// nolint:dupl // Duplicate test setup is acceptable in tests for readability
package chain

import (
	"context"
	"errors"
	"testing"

	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"
	testifymock "github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	coreV1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	gitproviderv2 "github.com/epam/edp-codebase-operator/v2/pkg/git"
	gitServerMocks "github.com/epam/edp-codebase-operator/v2/pkg/git/mocks"
)

func TestCheckReferenceExists_ServeRequest(t *testing.T) {
	scheme := runtime.NewScheme()
	err := codebaseApi.AddToScheme(scheme)
	require.NoError(t, err)
	err = coreV1.AddToScheme(scheme)
	require.NoError(t, err)
	t.Setenv("WORKING_DIR", t.TempDir())

	tests := []struct {
		name           string
		codebaseBranch *codebaseApi.CodebaseBranch
		objects        []runtime.Object
		gitClient      func() gitproviderv2.Git
		wantErr        require.ErrorAssertionFunc
	}{
		{
			name: "success, commit hash exists",
			codebaseBranch: &codebaseApi.CodebaseBranch{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test",
					Namespace: "default",
				},
				Spec: codebaseApi.CodebaseBranchSpec{
					CodebaseName: "test-codebase",
					BranchName:   "main",
					FromCommit:   "bfba920bd3bdebc9ae1c4475d70391152645b2a4",
				},
			},
			objects: []runtime.Object{
				&codebaseApi.Codebase{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "test-codebase",
						Namespace: "default",
					},
					Spec: codebaseApi.CodebaseSpec{
						GitServer: "test-git-server",
					},
				},
				&codebaseApi.GitServer{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "test-git-server",
						Namespace: "default",
					},
					Spec: codebaseApi.GitServerSpec{
						URL:       "https://git.example.com",
						SecretRef: &codebaseApi.GitServerSecretRef{Name: "git-secret"},
					},
				},
				&coreV1.Secret{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "git-secret",
						Namespace: "default",
					},
					Data: map[string][]byte{"token": []byte("tkn"), "username": []byte("bot")},
				},
			},
			gitClient: func() gitproviderv2.Git {
				mGit := gitServerMocks.NewMockGit(t)
				mGit.On(
					"ResolveRemoteReference",
					testifymock.Anything,
					testifymock.Anything,
					testifymock.Anything,
				).Return("bfba920bd3bdebc9ae1c4475d70391152645b2a4", nil)

				return mGit
			},
			wantErr: require.NoError,
		},
		{
			name: "success, branch reference exists",
			codebaseBranch: &codebaseApi.CodebaseBranch{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test",
					Namespace: "default",
				},
				Spec: codebaseApi.CodebaseBranchSpec{
					CodebaseName: "test-codebase",
					BranchName:   "feature",
					FromCommit:   "main",
				},
			},
			objects: []runtime.Object{
				&codebaseApi.Codebase{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "test-codebase",
						Namespace: "default",
					},
					Spec: codebaseApi.CodebaseSpec{
						GitServer: "test-git-server",
					},
				},
				&codebaseApi.GitServer{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "test-git-server",
						Namespace: "default",
					},
					Spec: codebaseApi.GitServerSpec{
						URL:       "https://git.example.com",
						SecretRef: &codebaseApi.GitServerSecretRef{Name: "git-secret"},
					},
				},
				&coreV1.Secret{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "git-secret",
						Namespace: "default",
					},
					Data: map[string][]byte{"token": []byte("tkn"), "username": []byte("bot")},
				},
			},
			gitClient: func() gitproviderv2.Git {
				mGit := gitServerMocks.NewMockGit(t)
				mGit.On(
					"ResolveRemoteReference",
					testifymock.Anything,
					testifymock.Anything,
					testifymock.Anything,
				).Return("bfba920bd3bdebc9ae1c4475d70391152645b2a4", nil)

				return mGit
			},
			wantErr: require.NoError,
		},
		{
			name: "failed, reference doesn't exist",
			codebaseBranch: &codebaseApi.CodebaseBranch{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test",
					Namespace: "default",
				},
				Spec: codebaseApi.CodebaseBranchSpec{
					CodebaseName: "test-codebase",
					BranchName:   "main",
					FromCommit:   "non-existent",
				},
			},
			objects: []runtime.Object{
				&codebaseApi.Codebase{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "test-codebase",
						Namespace: "default",
					},
					Spec: codebaseApi.CodebaseSpec{
						GitServer: "test-git-server",
					},
				},
				&codebaseApi.GitServer{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "test-git-server",
						Namespace: "default",
					},
					Spec: codebaseApi.GitServerSpec{
						URL:       "https://git.example.com",
						SecretRef: &codebaseApi.GitServerSecretRef{Name: "git-secret"},
					},
				},
				&coreV1.Secret{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "git-secret",
						Namespace: "default",
					},
					Data: map[string][]byte{"token": []byte("tkn"), "username": []byte("bot")},
				},
			},
			gitClient: func() gitproviderv2.Git {
				mGit := gitServerMocks.NewMockGit(t)
				mGit.On(
					"ResolveRemoteReference",
					testifymock.Anything,
					testifymock.Anything,
					testifymock.Anything,
				).Return("", gitproviderv2.ErrReferenceNotFound)

				return mGit
			},
			wantErr: func(t require.TestingT, err error, _ ...any) {
				require.Error(t, err)
				require.Contains(t, err.Error(), "reference non-existent doesn't exist")
			},
		},
		{
			name: "skip, reference is empty",
			codebaseBranch: &codebaseApi.CodebaseBranch{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test",
					Namespace: "default",
				},
			},
			gitClient: func() gitproviderv2.Git {
				return gitServerMocks.NewMockGit(t)
			},
			wantErr: require.NoError,
		},
		{
			name: "skip, git branch already created",
			codebaseBranch: &codebaseApi.CodebaseBranch{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test",
					Namespace: "default",
				},
				Spec: codebaseApi.CodebaseBranchSpec{
					CodebaseName: "test-codebase",
					BranchName:   "main",
					FromCommit:   "bfba920bd3bdebc9ae1c4475d70391152645b2a4",
				},
				Status: codebaseApi.CodebaseBranchStatus{
					Git: codebaseApi.CodebaseBranchGitStatusBranchCreated,
				},
			},
			gitClient: func() gitproviderv2.Git {
				return gitServerMocks.NewMockGit(t)
			},
			wantErr: require.NoError,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gitProvider := tt.gitClient()

			c := CheckReferenceExists{
				Client: fake.NewClientBuilder().WithScheme(scheme).WithRuntimeObjects(tt.objects...).Build(),
				GitProviderFactory: func(cfg gitproviderv2.Config) gitproviderv2.Git {
					return gitProvider
				},
			}

			err := c.ServeRequest(ctrl.LoggerInto(context.Background(), logr.Discard()), tt.codebaseBranch)

			tt.wantErr(t, err)
		})
	}
}

func TestCheckReferenceExists_ServeRequest_ReferenceNotChecked(t *testing.T) {
	scheme := runtime.NewScheme()
	require.NoError(t, codebaseApi.AddToScheme(scheme))
	require.NoError(t, coreV1.AddToScheme(scheme))

	objects := []runtime.Object{
		&codebaseApi.Codebase{
			ObjectMeta: metav1.ObjectMeta{Name: "test-app", Namespace: "default"},
			Spec:       codebaseApi.CodebaseSpec{GitServer: "gitserver", GitUrlPath: "/group/test-app"},
		},
		&codebaseApi.GitServer{
			ObjectMeta: metav1.ObjectMeta{Name: "gitserver", Namespace: "default"},
			Spec: codebaseApi.GitServerSpec{
				URL:       "https://git.example.com",
				SecretRef: &codebaseApi.GitServerSecretRef{Name: "secret"},
			},
		},
	}
	secret := &coreV1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "secret", Namespace: "default"},
		Data:       map[string][]byte{"token": []byte("tkn"), "username": []byte("bot")},
	}

	tests := []struct {
		name    string
		objects []runtime.Object
		wantErr string
	}{
		{name: "no GitServer secret", objects: objects, wantErr: "failed to get GitServer secret secret"},
		{name: "remote not reachable", objects: append(objects[:2:2], secret), wantErr: "connection refused"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			git := gitServerMocks.NewMockGit(t)
			git.EXPECT().ResolveRemoteReference(testifymock.Anything, testifymock.Anything, "v1.0.0").
				Return("", errors.New("connection refused")).Maybe()

			branch := &codebaseApi.CodebaseBranch{
				ObjectMeta: metav1.ObjectMeta{Name: "test-app-feature", Namespace: "default"},
				Spec: codebaseApi.CodebaseBranchSpec{
					CodebaseName: "test-app",
					BranchName:   "feature",
					FromCommit:   "v1.0.0",
				},
			}

			err := CheckReferenceExists{
				Client:             fake.NewClientBuilder().WithScheme(scheme).WithRuntimeObjects(tt.objects...).Build(),
				GitProviderFactory: func(gitproviderv2.Config) gitproviderv2.Git { return git },
			}.ServeRequest(context.Background(), branch)

			require.ErrorContains(t, err, "failed to check reference v1.0.0")
			require.ErrorContains(t, err, tt.wantErr)
			assert.NotContains(t, branch.Status.DetailedMessage, "doesn't exist")
		})
	}
}

func TestCheckReferenceExists_ServeRequest_SecretRef(t *testing.T) {
	scheme := runtime.NewScheme()
	require.NoError(t, codebaseApi.AddToScheme(scheme))
	require.NoError(t, coreV1.AddToScheme(scheme))

	tests := []struct {
		name        string
		spec        codebaseApi.GitServerSpec
		wantConfigs []gitproviderv2.Config
		wantErr     string
	}{
		{
			name: "secretRef: HTTPS with the secret username and token",
			spec: codebaseApi.GitServerSpec{
				GitProvider: codebaseApi.GitProviderGitlab,
				URL:         "https://gitlab.example.com",
				SecretRef:   &codebaseApi.GitServerSecretRef{Name: "secret"},
			},
			wantConfigs: []gitproviderv2.Config{{Token: "tkn", Username: "bot"}},
		},
		{
			name: "legacy GitServer: no Git operation",
			spec: codebaseApi.GitServerSpec{
				GitProvider:      codebaseApi.GitProviderGitlab,
				URL:              "https://gitlab.example.com",
				NameSshKeySecret: "secret",
			},
			wantErr: "GitServer gitserver has no secretRef: set spec.secretRef.name, see the GitServer status",
		},
		{
			name: "refused url: no Git operation",
			spec: codebaseApi.GitServerSpec{
				GitProvider: codebaseApi.GitProviderGitlab,
				URL:         "https://bot:s3cret@gitlab.example.com",
				SecretRef:   &codebaseApi.GitServerSecretRef{Name: "secret"},
			},
			wantErr: "failed to check reference v1.0.0: " +
				"GitServer gitserver: spec.url must be https://host or https://host:port",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			codebase := &codebaseApi.Codebase{
				ObjectMeta: metav1.ObjectMeta{Name: "test-app", Namespace: "default"},
				Spec:       codebaseApi.CodebaseSpec{GitServer: "gitserver", GitUrlPath: "/group/test-app"},
			}
			gitServer := &codebaseApi.GitServer{
				ObjectMeta: metav1.ObjectMeta{Name: "gitserver", Namespace: "default"},
				Spec:       tt.spec,
			}
			secret := &coreV1.Secret{
				ObjectMeta: metav1.ObjectMeta{Name: "secret", Namespace: "default"},
				Data: map[string][]byte{
					"token":    []byte("tkn"),
					"username": []byte("bot"),
				},
			}
			branch := &codebaseApi.CodebaseBranch{
				ObjectMeta: metav1.ObjectMeta{Name: "test-app-feature", Namespace: "default"},
				Spec: codebaseApi.CodebaseBranchSpec{
					CodebaseName: "test-app",
					BranchName:   "feature",
					FromCommit:   "v1.0.0",
				},
			}

			git := gitServerMocks.NewMockGit(t)
			if tt.wantErr == "" {
				git.EXPECT().
					ResolveRemoteReference(testifymock.Anything, "https://gitlab.example.com/group/test-app.git", "v1.0.0").
					Return("abc", nil)
			}

			var configs []gitproviderv2.Config

			err := CheckReferenceExists{
				Client: fake.NewClientBuilder().WithScheme(scheme).WithObjects(codebase, gitServer, secret, branch).Build(),
				GitProviderFactory: func(cfg gitproviderv2.Config) gitproviderv2.Git {
					configs = append(configs, cfg)

					return git
				},
			}.ServeRequest(context.Background(), branch)

			assert.Equal(t, tt.wantConfigs, configs)

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				assert.Contains(t, branch.Status.DetailedMessage, tt.wantErr)

				return
			}

			require.NoError(t, err)
		})
	}
}
