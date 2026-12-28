package webhook

import (
	"context"
	"testing"

	"github.com/go-logr/logr"
	"github.com/stretchr/testify/require"
	v1 "k8s.io/api/admission/v1"
	metaV1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
)

func TestCodebaseWebhook_ValidateCreate(t *testing.T) {
	t.Parallel()

	scheme := runtime.NewScheme()
	require.NoError(t, codebaseApi.AddToScheme(scheme))

	makeGitUrlPathExistsTestCase := func(name, gitUrlPath string) struct {
		name    string
		client  client.Client
		ctx     context.Context
		obj     runtime.Object
		wantErr require.ErrorAssertionFunc
	} {
		return struct {
			name    string
			client  client.Client
			ctx     context.Context
			obj     runtime.Object
			wantErr require.ErrorAssertionFunc
		}{
			name: name,
			client: fake.NewClientBuilder().WithScheme(scheme).WithObjects(&codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{
					Name:      "codebase2",
					Namespace: "default",
				},
				Spec: codebaseApi.CodebaseSpec{
					GitUrlPath: "user/repo",
					Strategy:   codebaseApi.Import,
					Lang:       "java",
				},
			}).Build(),
			ctx: admission.NewContextWithRequest(context.Background(), admission.Request{
				AdmissionRequest: v1.AdmissionRequest{
					Name:      "codebase",
					Namespace: "default",
				},
			}),
			obj: &codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{
					Name:      "codebase",
					Namespace: "default",
				},
				Spec: codebaseApi.CodebaseSpec{
					GitUrlPath: gitUrlPath,
					Strategy:   codebaseApi.Import,
					Lang:       "java",
					Versioning: codebaseApi.Versioning{
						Type: codebaseApi.VersioningTypDefault,
					},
				},
			},
			wantErr: func(t require.TestingT, err error, _ ...any) {
				require.Error(t, err)

				require.Contains(t, err.Error(), "codebase codebase2 with GitUrlPath user/repo already exists")
			},
		}
	}

	tests := []struct {
		name    string
		client  client.Client
		ctx     context.Context
		obj     runtime.Object
		wantErr require.ErrorAssertionFunc
	}{
		makeGitUrlPathExistsTestCase("should return error if GitUrlPath already exists", "user/repo"),
		makeGitUrlPathExistsTestCase(
			"should return error if GitUrlPath already exists with, check .git suffix",
			"user/repo.git",
		),
		{
			name: "should skip codebase with same GitUrlPath in the another namespace",
			client: fake.NewClientBuilder().WithScheme(scheme).WithObjects(&codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{
					Name:      "codebase2",
					Namespace: "prod",
				},
				Spec: codebaseApi.CodebaseSpec{
					GitUrlPath: "user/repo",
					Strategy:   codebaseApi.Import,
					Lang:       "java",
				},
			}).Build(),
			ctx: admission.NewContextWithRequest(context.Background(), admission.Request{
				AdmissionRequest: v1.AdmissionRequest{
					Name:      "codebase",
					Namespace: "default",
				},
			}),
			obj: &codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{
					Name:      "codebase",
					Namespace: "default",
				},
				Spec: codebaseApi.CodebaseSpec{
					GitUrlPath: "user/repo",
					Strategy:   codebaseApi.Import,
					Lang:       "java",
					Versioning: codebaseApi.Versioning{
						Type: codebaseApi.VersioningTypDefault,
					},
				},
			},
			wantErr: require.NoError,
		},
		{
			name:   "invalid admission.Request",
			client: fake.NewClientBuilder().WithScheme(scheme).Build(),
			ctx:    context.Background(),
			wantErr: func(t require.TestingT, err error, _ ...any) {
				require.Error(t, err)

				require.Contains(t, err.Error(), "expected admission.Request in ctx")
			},
		},
		{
			name:   "should return error if GitUrlPath is not valid",
			client: fake.NewClientBuilder().WithScheme(scheme).Build(),
			ctx: admission.NewContextWithRequest(context.Background(), admission.Request{
				AdmissionRequest: v1.AdmissionRequest{
					Name:      "codebase",
					Namespace: "default",
				},
			}),
			obj: &codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{
					Name:      "codebase",
					Namespace: "default",
				},
				Spec: codebaseApi.CodebaseSpec{
					GitUrlPath: ".git",
					Strategy:   codebaseApi.Import,
					Lang:       "java",
					Versioning: codebaseApi.Versioning{
						Type: codebaseApi.VersioningTypDefault,
					},
				},
			},
			wantErr: func(t require.TestingT, err error, _ ...any) {
				require.Error(t, err)

				require.Contains(t, err.Error(), "gitUrlPath .git is invalid")
			},
		},
		{
			name:   "skip validation - wrong object",
			client: fake.NewClientBuilder().WithScheme(scheme).Build(),
			ctx: admission.NewContextWithRequest(context.Background(), admission.Request{
				AdmissionRequest: v1.AdmissionRequest{
					Name:      "codebase",
					Namespace: "default",
				},
			}),
			obj: &codebaseApi.CodebaseBranch{
				ObjectMeta: metaV1.ObjectMeta{
					Name:      "branch",
					Namespace: "default",
				},
			},
			wantErr: require.NoError,
		},
		{
			name: "nil GitUrlPath in existing codebase",
			client: fake.NewClientBuilder().WithScheme(scheme).WithObjects(&codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{
					Name:      "codebase2",
					Namespace: "default",
				},
			}).Build(),
			ctx: admission.NewContextWithRequest(context.Background(), admission.Request{
				AdmissionRequest: v1.AdmissionRequest{
					Name:      "codebase",
					Namespace: "default",
				},
			}),
			obj: &codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{
					Name:      "codebase",
					Namespace: "default",
				},
				Spec: codebaseApi.CodebaseSpec{
					GitUrlPath: "user/repo",
					Strategy:   codebaseApi.Import,
					Lang:       "java",
					Versioning: codebaseApi.Versioning{
						Type: codebaseApi.VersioningTypDefault,
					},
				},
			},
			wantErr: require.NoError,
		},
		{
			name:   "should return error if TriggerType is not valid",
			client: fake.NewClientBuilder().WithScheme(scheme).Build(),
			ctx: admission.NewContextWithRequest(context.Background(), admission.Request{
				AdmissionRequest: v1.AdmissionRequest{
					Name:      "codebase",
					Namespace: "default",
				},
			}),
			obj: &codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{
					Name:      "codebase",
					Namespace: "default",
				},
				Spec: codebaseApi.CodebaseSpec{
					Strategy: "invalid",
					Lang:     "java",
					Versioning: codebaseApi.Versioning{
						Type: codebaseApi.VersioningTypDefault,
					},
				},
			},
			wantErr: func(t require.TestingT, err error, _ ...any) {
				require.Error(t, err)

				require.Contains(t, err.Error(), "provided unsupported repository strategy")
			},
		},
		{
			name:   "should return error if Lang is not valid",
			client: fake.NewClientBuilder().WithScheme(scheme).Build(),
			ctx: admission.NewContextWithRequest(context.Background(), admission.Request{
				AdmissionRequest: v1.AdmissionRequest{
					Name:      "codebase",
					Namespace: "default",
				},
			}),
			obj: &codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{
					Name:      "codebase",
					Namespace: "default",
				},
				Spec: codebaseApi.CodebaseSpec{
					Strategy: codebaseApi.Import,
					Lang:     "lang",
					Versioning: codebaseApi.Versioning{
						Type: codebaseApi.VersioningTypDefault,
					},
				},
			},
			wantErr: func(t require.TestingT, err error, _ ...any) {
				require.Error(t, err)

				require.Contains(t, err.Error(), "provided unsupported language")
			},
		},
		{
			name:   "codebase name contains --",
			client: fake.NewClientBuilder().WithScheme(scheme).Build(),
			ctx: admission.NewContextWithRequest(context.Background(), admission.Request{
				AdmissionRequest: v1.AdmissionRequest{
					Name:      "code--base",
					Namespace: "default",
				},
			}),
			obj: &codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{
					Name:      "code--base",
					Namespace: "default",
				},
				Spec: codebaseApi.CodebaseSpec{
					Strategy: codebaseApi.Import,
					Lang:     "java",
					Versioning: codebaseApi.Versioning{
						Type: codebaseApi.VersioningTypDefault,
					},
				},
			},
			wantErr: func(t require.TestingT, err error, _ ...any) {
				require.Error(t, err)

				require.Contains(t, err.Error(), "codebase name shouldn't contain '--' symbol")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := NewCodebaseValidationWebhook(tt.client, logr.Discard())

			_, err := r.ValidateCreate(tt.ctx, tt.obj)
			tt.wantErr(t, err)
		})
	}
}

func TestCodebaseValidationWebhook_ValidateUpdate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		ctx     context.Context
		newObj  runtime.Object
		oldObj  runtime.Object
		wantErr require.ErrorAssertionFunc
	}{
		{
			name: "invalid admission.Request",
			ctx:  context.Background(),
			newObj: &codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{
					Name:      "codebase",
					Namespace: "default",
				},
			},
			oldObj: &codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{
					Name:      "codebase",
					Namespace: "default",
				},
			},
			wantErr: func(t require.TestingT, err error, _ ...any) {
				require.Error(t, err)

				require.Contains(t, err.Error(), "expected admission.Request in ctx")
			},
		},
		{
			name: "should return error if TriggerType is not valid",
			ctx: admission.NewContextWithRequest(context.Background(), admission.Request{
				AdmissionRequest: v1.AdmissionRequest{
					Name:      "codebase",
					Namespace: "default",
				},
			}),
			newObj: &codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{
					Name:      "codebase",
					Namespace: "default",
				},
				Spec: codebaseApi.CodebaseSpec{
					Strategy: "invalid",
					Lang:     "java",
				},
			},
			wantErr: func(t require.TestingT, err error, _ ...any) {
				require.Error(t, err)

				require.Contains(t, err.Error(), "provided unsupported repository strategy")
			},
		},
		{
			name: "should return error if Lang is not valid",
			ctx: admission.NewContextWithRequest(context.Background(), admission.Request{
				AdmissionRequest: v1.AdmissionRequest{
					Name:      "codebase",
					Namespace: "default",
				},
			}),
			newObj: &codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{
					Name:      "codebase",
					Namespace: "default",
				},
				Spec: codebaseApi.CodebaseSpec{
					Strategy: codebaseApi.Import,
					Lang:     "lang",
				},
			},
			wantErr: func(t require.TestingT, err error, _ ...any) {
				require.Error(t, err)

				require.Contains(t, err.Error(), "provided unsupported language")
			},
		},
		{
			name: "should restrict update with protected label",
			ctx: admission.NewContextWithRequest(context.Background(), admission.Request{
				AdmissionRequest: v1.AdmissionRequest{
					Name:      "codebase",
					Namespace: "default",
				},
			}),
			newObj: &codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{
					Name:   "codebase",
					Labels: map[string]string{protectedLabel: updateOperation},
				},
				Spec: codebaseApi.CodebaseSpec{
					Strategy: codebaseApi.Import,
					Lang:     "java",
					Versioning: codebaseApi.Versioning{
						Type: codebaseApi.VersioningTypDefault,
					},
				},
			},
			oldObj: &codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{
					Name:   "codebase",
					Labels: map[string]string{protectedLabel: "update"},
				},
				Spec: codebaseApi.CodebaseSpec{
					Strategy: codebaseApi.Import,
					Lang:     "go",
					Versioning: codebaseApi.Versioning{
						Type: codebaseApi.VersioningTypDefault,
					},
				},
			},
			wantErr: func(t require.TestingT, err error, _ ...any) {
				require.Error(t, err)

				require.Contains(t, err.Error(), "resource contains label that protects it from modification")
			},
		},
		{
			name: "should skip with protected label if spec is not updated",
			ctx: admission.NewContextWithRequest(context.Background(), admission.Request{
				AdmissionRequest: v1.AdmissionRequest{
					Name:      "codebase",
					Namespace: "default",
				},
			}),
			newObj: &codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{
					Name:   "codebase",
					Labels: map[string]string{protectedLabel: updateOperation},
				},
				Spec: codebaseApi.CodebaseSpec{
					Strategy: codebaseApi.Import,
					Lang:     "java",
					Versioning: codebaseApi.Versioning{
						Type: codebaseApi.VersioningTypDefault,
					},
				},
			},
			oldObj: &codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{
					Name:   "codebase",
					Labels: map[string]string{protectedLabel: updateOperation},
				},
				Spec: codebaseApi.CodebaseSpec{
					Strategy: codebaseApi.Import,
					Lang:     "java",
					Versioning: codebaseApi.Versioning{
						Type: codebaseApi.VersioningTypDefault,
					},
				},
			},
			wantErr: require.NoError,
		},
		{
			name: "skip validation",
			ctx: admission.NewContextWithRequest(context.Background(), admission.Request{
				AdmissionRequest: v1.AdmissionRequest{
					Name:      "codebase",
					Namespace: "default",
				},
			}),
			newObj: &codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{
					Name:      "codebase",
					Namespace: "default",
				},
				Spec: codebaseApi.CodebaseSpec{
					Strategy: codebaseApi.Import,
					Lang:     "java",
					Versioning: codebaseApi.Versioning{
						Type: codebaseApi.VersioningTypDefault,
					},
				},
			},
			wantErr: require.NoError,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := NewCodebaseValidationWebhook(fake.NewClientBuilder().Build(), logr.Discard())

			_, err := r.ValidateUpdate(tt.ctx, tt.oldObj, tt.newObj)
			tt.wantErr(t, err)
		})
	}
}

func TestCodebaseValidationWebhook_ValidateDelete(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		ctx     context.Context
		obj     runtime.Object
		wantErr require.ErrorAssertionFunc
	}{
		{
			name: "invalid admission.Request",
			ctx:  context.Background(),
			obj: &codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{
					Name:      "codebase",
					Namespace: "default",
				},
			},
			wantErr: func(t require.TestingT, err error, _ ...any) {
				require.Error(t, err)

				require.Contains(t, err.Error(), "expected admission.Request in ctx")
			},
		},
		{
			name: "should restrict delete with protected label",
			ctx: admission.NewContextWithRequest(context.Background(), admission.Request{
				AdmissionRequest: v1.AdmissionRequest{
					Name:      "codebase",
					Namespace: "default",
				},
			}),
			obj: &codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{
					Name:   "codebase",
					Labels: map[string]string{protectedLabel: deleteOperation},
				},
			},
			wantErr: func(t require.TestingT, err error, i ...interface{}) {
				require.Error(t, err)
				require.Contains(t, err.Error(), "resource contains label that protects it from deletion")
			},
		},
		{
			name: "skip validation",
			ctx: admission.NewContextWithRequest(context.Background(), admission.Request{
				AdmissionRequest: v1.AdmissionRequest{
					Name:      "codebase",
					Namespace: "default",
				},
			}),
			obj: &codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{
					Name:      "codebase",
					Namespace: "default",
				},
			},
			wantErr: require.NoError,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := NewCodebaseValidationWebhook(fake.NewClientBuilder().Build(), logr.Discard())

			_, err := r.ValidateDelete(tt.ctx, tt.obj)
			tt.wantErr(t, err)
		})
	}
}

func TestCodebaseValidationWebhook_ValidateCreate_DuplicateGitUrlPath(t *testing.T) {
	t.Parallel()

	scheme := runtime.NewScheme()
	require.NoError(t, codebaseApi.AddToScheme(scheme))

	tests := []struct {
		name         string
		existingPath string
		newGitServer string
		newPath      string
		wantErr      string
	}{
		{
			name:         "same path",
			existingPath: "/owner/repo",
			newGitServer: "github",
			newPath:      "/owner/repo",
			wantErr:      "codebase existing with GitUrlPath /owner/repo already exists on GitServer github",
		},
		{
			name:         "case",
			existingPath: "/Owner/Repo",
			newGitServer: "github",
			newPath:      "/owner/repo",
			wantErr:      "codebase existing with GitUrlPath /Owner/Repo already exists on GitServer github",
		},
		{
			name:         "case on another GitServer",
			existingPath: "/Owner/Repo",
			newGitServer: "gitlab",
			newPath:      "/owner/repo",
			wantErr:      "codebase existing with GitUrlPath /Owner/Repo already exists on GitServer github",
		},
		{
			name:         "leading slash",
			existingPath: "owner/repo",
			newGitServer: "github",
			newPath:      "/owner/repo",
			wantErr:      "codebase existing with GitUrlPath owner/repo already exists on GitServer github",
		},
		{
			name:         "trailing slash",
			existingPath: "/owner/repo/",
			newGitServer: "github",
			newPath:      "/owner/repo",
			wantErr:      "codebase existing with GitUrlPath /owner/repo/ already exists on GitServer github",
		},
		{
			name:         "repeated slashes",
			existingPath: "/owner/repo",
			newGitServer: "github",
			newPath:      "//owner///repo",
			wantErr:      "codebase existing with GitUrlPath /owner/repo already exists on GitServer github",
		},
		{
			name:         ".git suffix",
			existingPath: "/owner/repo.git",
			newGitServer: "github",
			newPath:      "/owner/repo",
			wantErr:      "codebase existing with GitUrlPath /owner/repo.git already exists on GitServer github",
		},
		{
			name:         "all forms combined",
			existingPath: "/Owner//Repo",
			newGitServer: "github",
			newPath:      "owner/repo.git/",
			wantErr:      "codebase existing with GitUrlPath /Owner//Repo already exists on GitServer github",
		},
		{
			name:         "another repository",
			existingPath: "/owner/repo",
			newGitServer: "github",
			newPath:      "/owner/repo-2",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			k8sClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(&codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{Name: "existing", Namespace: "default"},
				Spec:       codebaseApi.CodebaseSpec{GitServer: "github", GitUrlPath: tt.existingPath},
			}).Build()

			ctx := admission.NewContextWithRequest(context.Background(), admission.Request{
				AdmissionRequest: v1.AdmissionRequest{Name: "new", Namespace: "default"},
			})

			_, err := NewCodebaseValidationWebhook(k8sClient, logr.Discard()).ValidateCreate(ctx, &codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{Name: "new", Namespace: "default"},
				Spec: codebaseApi.CodebaseSpec{
					GitServer:  tt.newGitServer,
					GitUrlPath: tt.newPath,
					Strategy:   codebaseApi.Import,
					Lang:       "java",
					Versioning: codebaseApi.Versioning{Type: codebaseApi.VersioningTypDefault},
				},
			})

			if tt.wantErr == "" {
				require.NoError(t, err)

				return
			}

			require.EqualError(t, err, tt.wantErr)
		})
	}
}

func TestCodebaseValidationWebhook_ValidateUpdate_DuplicateGitUrlPath(t *testing.T) {
	t.Parallel()

	scheme := runtime.NewScheme()
	require.NoError(t, codebaseApi.AddToScheme(scheme))

	makeCodebase := func(name, gitUrlPath string) *codebaseApi.Codebase {
		return &codebaseApi.Codebase{
			ObjectMeta: metaV1.ObjectMeta{Name: name, Namespace: "default"},
			Spec: codebaseApi.CodebaseSpec{
				GitServer:  "git",
				GitUrlPath: gitUrlPath,
				Strategy:   codebaseApi.Import,
				Lang:       "java",
				Versioning: codebaseApi.Versioning{Type: codebaseApi.VersioningTypDefault},
			},
		}
	}

	k8sClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(
		makeCodebase("first", "/Owner/Repo"),
		makeCodebase("second", "/owner/repo"),
	).Build()

	ctx := admission.NewContextWithRequest(context.Background(), admission.Request{
		AdmissionRequest: v1.AdmissionRequest{Name: "second", Namespace: "default"},
	})

	_, err := NewCodebaseValidationWebhook(k8sClient, logr.Discard()).ValidateUpdate(
		ctx,
		makeCodebase("second", "/owner/repo"),
		makeCodebase("second", "/owner/repo"),
	)

	require.NoError(t, err)
}

func TestCodebaseValidationWebhook_ValidateUpdate_Language(t *testing.T) {
	t.Parallel()

	const unsupported = "unsupported-language"

	tests := []struct {
		name    string
		oldLang string
		newLang string
		wantErr bool
	}{
		{name: "same unsupported language", oldLang: unsupported, newLang: unsupported},
		{name: "unsupported to supported", oldLang: unsupported, newLang: "other"},
		{name: "supported to unsupported", oldLang: "other", newLang: unsupported, wantErr: true},
		{name: "unsupported to other unsupported", oldLang: unsupported, newLang: "cobol", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			webhook, ctx := cloneURLWebhook(t)

			oldCodebase := cloneCodebase(codebaseApi.Create, nil)
			oldCodebase.Spec.Lang = tt.oldLang

			newCodebase := cloneCodebase(codebaseApi.Create, nil)
			newCodebase.Spec.Lang = tt.newLang

			_, err := webhook.ValidateUpdate(ctx, oldCodebase, newCodebase)

			if !tt.wantErr {
				require.NoError(t, err)

				return
			}

			require.ErrorContains(t, err, "provided unsupported language: "+tt.newLang)
		})
	}
}
