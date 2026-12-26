package objectmodifier

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metaV1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	"github.com/epam/edp-codebase-operator/v2/pkg/util"
)

func Test_trimCodebaseGitSuffix(t *testing.T) {
	t.Parallel()

	type args struct {
		codebase *codebaseApi.Codebase
	}

	tests := []struct {
		name         string
		args         args
		want         bool
		wantCodebase *codebaseApi.Codebase
	}{
		{
			name: "should trim .git",
			args: args{
				codebase: &codebaseApi.Codebase{
					Spec: codebaseApi.CodebaseSpec{
						Strategy:   util.ImportStrategy,
						GitUrlPath: "/some/test/path.git",
					},
				},
			},
			want: true,
			wantCodebase: &codebaseApi.Codebase{
				Spec: codebaseApi.CodebaseSpec{
					Strategy:   util.ImportStrategy,
					GitUrlPath: "/some/test/path",
				},
			},
		},
		{
			name: "should trim multiple .git",
			args: args{
				codebase: &codebaseApi.Codebase{
					Spec: codebaseApi.CodebaseSpec{
						Strategy:   util.ImportStrategy,
						GitUrlPath: "/some/test/path.git.git.git",
					},
				},
			},
			want: true,
			wantCodebase: &codebaseApi.Codebase{
				Spec: codebaseApi.CodebaseSpec{
					Strategy:   util.ImportStrategy,
					GitUrlPath: "/some/test/path",
				},
			},
		},
		{
			name: "should not update because of no .git suffix",
			args: args{
				codebase: &codebaseApi.Codebase{
					Spec: codebaseApi.CodebaseSpec{
						Strategy:   util.ImportStrategy,
						GitUrlPath: "/some/test/path",
					},
				},
			},
			want: false,
			wantCodebase: &codebaseApi.Codebase{
				Spec: codebaseApi.CodebaseSpec{
					Strategy:   util.ImportStrategy,
					GitUrlPath: "/some/test/path",
				},
			},
		},
		{
			name: "should not update because of empty GitUrlPath",
			args: args{
				codebase: &codebaseApi.Codebase{
					Spec: codebaseApi.CodebaseSpec{
						Strategy:   util.ImportStrategy,
						GitUrlPath: "",
					},
				},
			},
			want: false,
			wantCodebase: &codebaseApi.Codebase{
				Spec: codebaseApi.CodebaseSpec{
					Strategy:   util.ImportStrategy,
					GitUrlPath: "",
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := trimCodebaseGitSuffix(tt.args.codebase)

			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.wantCodebase, tt.args.codebase)
		})
	}
}

func Test_addCodebaseGitSuffix(t *testing.T) {
	t.Parallel()

	type args struct {
		codebase *codebaseApi.Codebase
	}

	tests := []struct {
		name         string
		args         args
		want         bool
		wantCodebase *codebaseApi.Codebase
	}{
		{
			name: "should add .git",
			args: args{
				codebase: &codebaseApi.Codebase{
					Spec: codebaseApi.CodebaseSpec{
						Strategy:   util.CloneStrategy,
						Repository: &codebaseApi.Repository{Url: "/some/test/path"},
					},
				},
			},
			want: true,
			wantCodebase: &codebaseApi.Codebase{
				Spec: codebaseApi.CodebaseSpec{
					Strategy:   util.CloneStrategy,
					Repository: &codebaseApi.Repository{Url: "/some/test/path.git"},
				},
			},
		},
		{
			name: "should leave one .git",
			args: args{
				codebase: &codebaseApi.Codebase{
					Spec: codebaseApi.CodebaseSpec{
						Strategy:   util.CloneStrategy,
						Repository: &codebaseApi.Repository{Url: "/some/test/path.git.git.git"},
					},
				},
			},
			want: true,
			wantCodebase: &codebaseApi.Codebase{
				Spec: codebaseApi.CodebaseSpec{
					Strategy:   util.CloneStrategy,
					Repository: &codebaseApi.Repository{Url: "/some/test/path.git"},
				},
			},
		},
		{
			name: "should not update because of .git suffix",
			args: args{
				codebase: &codebaseApi.Codebase{
					Spec: codebaseApi.CodebaseSpec{
						Strategy:   util.CloneStrategy,
						Repository: &codebaseApi.Repository{Url: "/some/test/path.git"},
					},
				},
			},
			want: false,
			wantCodebase: &codebaseApi.Codebase{
				Spec: codebaseApi.CodebaseSpec{
					Strategy:   util.CloneStrategy,
					Repository: &codebaseApi.Repository{Url: "/some/test/path.git"},
				},
			},
		},
		{
			name: "should not update because of nil GitUrlPath",
			args: args{
				codebase: &codebaseApi.Codebase{
					Spec: codebaseApi.CodebaseSpec{
						Strategy:   util.CloneStrategy,
						Repository: &codebaseApi.Repository{Url: ""},
					},
				},
			},
			want: false,
			wantCodebase: &codebaseApi.Codebase{
				Spec: codebaseApi.CodebaseSpec{
					Strategy:   util.CloneStrategy,
					Repository: &codebaseApi.Repository{Url: ""},
				},
			},
		},
		{
			name: "should not update when strategy is not clone",
			args: args{
				codebase: &codebaseApi.Codebase{
					Spec: codebaseApi.CodebaseSpec{
						Strategy:   "create",
						Repository: &codebaseApi.Repository{Url: "/some/test/path"},
					},
				},
			},
			want: false,
			wantCodebase: &codebaseApi.Codebase{
				Spec: codebaseApi.CodebaseSpec{
					Strategy:   "create",
					Repository: &codebaseApi.Repository{Url: "/some/test/path"},
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := addCodebaseGitSuffix(tt.args.codebase)

			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.wantCodebase, tt.args.codebase)
		})
	}
}

func TestCodebaseModifier_Apply(t *testing.T) {
	t.Parallel()

	scheme := runtime.NewScheme()
	err := codebaseApi.AddToScheme(scheme)
	require.NoError(t, err)

	tests := []struct {
		name     string
		codebase *codebaseApi.Codebase
		notFound bool
		want     bool
		wantURL  string
		wantErr  assert.ErrorAssertionFunc
	}{
		{
			name: "should update Repository.Url",
			codebase: &codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{
					Name:      "test",
					Namespace: "test",
				},
				Spec: codebaseApi.CodebaseSpec{
					Repository: &codebaseApi.Repository{
						Url: "https://github/com/test/test.git.git",
					},
					Strategy: util.CloneStrategy,
				},
			},
			want:    true,
			wantURL: "https://github/com/test/test.git",
			wantErr: assert.NoError,
		},
		{
			name: "should not update",
			codebase: &codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{
					Name:      "test",
					Namespace: "test",
				},
				Spec: codebaseApi.CodebaseSpec{
					Repository: &codebaseApi.Repository{
						Url: "https://github/com/test/test.git",
					},
					Strategy: util.CloneStrategy,
				},
			},
			want:    false,
			wantURL: "https://github/com/test/test.git",
			wantErr: assert.NoError,
		},
		{
			name: "should add .git",
			codebase: &codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{
					Name:      "test",
					Namespace: "test",
				},
				Spec: codebaseApi.CodebaseSpec{
					Repository: &codebaseApi.Repository{
						Url: "https://git.example.com/o/a",
					},
					Strategy: util.CloneStrategy,
				},
			},
			want:    true,
			wantURL: "https://git.example.com/o/a.git",
			wantErr: assert.NoError,
		},
		{
			name: "should not update a host that contains .github",
			codebase: &codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{
					Name:      "test",
					Namespace: "test",
				},
				Spec: codebaseApi.CodebaseSpec{
					Repository: &codebaseApi.Repository{
						Url: "https://www.github.com/o/a.git",
					},
					Strategy: util.CloneStrategy,
				},
			},
			want:    false,
			wantURL: "https://www.github.com/o/a.git",
			wantErr: assert.NoError,
		},
		{
			name: "should not update a host that contains .gitlab",
			codebase: &codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{
					Name:      "test",
					Namespace: "test",
				},
				Spec: codebaseApi.CodebaseSpec{
					Repository: &codebaseApi.Repository{
						Url: "https://code.gitlab.example.com/o/a.git",
					},
					Strategy: util.CloneStrategy,
				},
			},
			want:    false,
			wantURL: "https://code.gitlab.example.com/o/a.git",
			wantErr: assert.NoError,
		},
		{
			name: "should not update without repository",
			codebase: &codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{
					Name:      "test",
					Namespace: "test",
				},
				Spec: codebaseApi.CodebaseSpec{
					Strategy: util.CloneStrategy,
				},
			},
			want:    false,
			wantErr: assert.NoError,
		},
		{
			name:     "fail because codebase not found",
			notFound: true,
			codebase: &codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{
					Name:      "test",
					Namespace: "test",
				},
				Spec: codebaseApi.CodebaseSpec{
					Repository: &codebaseApi.Repository{
						Url: "https://github/com/test/test.git.git",
					},
					Strategy: util.CloneStrategy,
				},
			},
			want: false,
			wantErr: func(t assert.TestingT, err error, msgAndArgs ...interface{}) bool {
				if assert.Error(t, err) {
					return assert.Contains(t, err.Error(), "failed to patch codebase")
				}

				return false
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			builder := fake.NewClientBuilder().WithScheme(scheme)
			if !tt.notFound {
				builder = builder.WithRuntimeObjects(tt.codebase.DeepCopy())
			}

			fakeClient := builder.Build()
			m := NewCodebaseModifier(fakeClient)

			got, err := m.Apply(context.Background(), tt.codebase)
			tt.wantErr(t, err)
			assert.Equal(t, tt.want, got)

			if err != nil {
				return
			}

			assert.Equal(t, tt.wantURL, util.CloneSourceURL(tt.codebase))

			again, err := m.Apply(context.Background(), tt.codebase)
			require.NoError(t, err)
			assert.False(t, again)
		})
	}
}
