package template

import (
	"context"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	coreV1 "k8s.io/api/core/v1"
	metaV1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	"github.com/epam/edp-codebase-operator/v2/pkg/platform"
	"github.com/epam/edp-codebase-operator/v2/pkg/util"
)

const (
	fakeName      string = "fake-name"
	fakeNamespace string = "fake-namespace"
)

func TestPrepareTemplates_ShouldPass(t *testing.T) {
	c := &codebaseApi.Codebase{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      fakeName,
			Namespace: fakeNamespace,
		},
		Spec: codebaseApi.CodebaseSpec{
			Type:             util.Application,
			Strategy:         codebaseApi.Create,
			DeploymentScript: "helm-chart",
			Lang:             "go",
		},
		Status: codebaseApi.CodebaseStatus{
			Git: *util.GetStringP("pushed"),
		},
	}
	config := &coreV1.ConfigMap{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      platform.KrciConfigMap,
			Namespace: fakeNamespace,
		},
	}

	scheme := runtime.NewScheme()
	require.NoError(t, codebaseApi.AddToScheme(scheme))
	require.NoError(t, coreV1.AddToScheme(scheme))

	fakeCl := fake.NewClientBuilder().WithScheme(scheme).WithRuntimeObjects(c, config).Build()

	t.Setenv(util.AssetsDirEnv, "../../../../build")

	err := PrepareTemplates(context.Background(), fakeCl, c, t.TempDir())
	assert.NoError(t, err)
}

func TestPrepareTemplates_ShouldSkipSonarConfig(t *testing.T) {
	c := &codebaseApi.Codebase{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      fakeName,
			Namespace: fakeNamespace,
		},
		Spec: codebaseApi.CodebaseSpec{
			Type:             util.Application,
			Strategy:         codebaseApi.Create,
			DeploymentScript: "helm-chart",
			Lang:             "go",
		},
		Status: codebaseApi.CodebaseStatus{
			Git: *util.GetStringP("pushed"),
		},
	}
	config := &coreV1.ConfigMap{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      platform.KrciConfigMap,
			Namespace: fakeNamespace,
		},
	}

	scheme := runtime.NewScheme()
	require.NoError(t, codebaseApi.AddToScheme(scheme))
	require.NoError(t, coreV1.AddToScheme(scheme))

	fakeCl := fake.NewClientBuilder().WithScheme(scheme).WithRuntimeObjects(c, config).Build()

	t.Setenv(util.AssetsDirEnv, "../../../../build")

	wd := t.TempDir()
	_, err := os.Create(path.Join(wd, "sonar-project.properties"))
	require.NoError(t, err)

	err = PrepareTemplates(context.Background(), fakeCl, c, wd)
	assert.NoError(t, err)
}

func TestPrepareTemplates_ShouldFailOnGetProjectUrl(t *testing.T) {
	c := &codebaseApi.Codebase{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      fakeName,
			Namespace: fakeNamespace,
		},
		Spec: codebaseApi.CodebaseSpec{
			Type:             util.Application,
			Strategy:         "fake",
			DeploymentScript: "helm-chart",
			Lang:             "go",
		},
	}
	config := &coreV1.ConfigMap{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      platform.KrciConfigMap,
			Namespace: fakeNamespace,
		},
	}

	scheme := runtime.NewScheme()
	require.NoError(t, coreV1.AddToScheme(scheme))
	require.NoError(t, codebaseApi.AddToScheme(scheme))

	fakeCl := fake.NewClientBuilder().WithScheme(scheme).WithRuntimeObjects(c, config).Build()

	t.Setenv(util.AssetsDirEnv, "../../../../build")

	err := PrepareTemplates(context.Background(), fakeCl, c, "/tmp")
	assert.Error(t, err)

	assert.Contains(t, err.Error(), "failed to get project url")
}

func TestPrepareTemplates_CloneSourceURL(t *testing.T) {
	const sourceURL = "https://git.example.com/outside/app.git"

	tests := []struct {
		name             string
		deploymentScript string
		lang             string
		repository       *codebaseApi.Repository
		wantURLIn        []string
		wantErr          string
	}{
		{
			name:             "helm chart, token",
			deploymentScript: util.HelmChartDeploymentScriptType,
			lang:             "go",
			repository: &codebaseApi.Repository{
				Url: "https://clone-user:s3cret@git.example.com/outside/app.git",
			},
			wantURLIn: []string{"deploy-templates/Chart.yaml", "deploy-templates/README.md"},
		},
		{
			name:             "rpm package, password with a slash",
			deploymentScript: util.RpmPackageDeploymentScriptType,
			lang:             "java",
			repository: &codebaseApi.Repository{
				Url: "https://clone-user:pa/s3cret@git.example.com/outside/app.git",
			},
			wantURLIn: []string{fakeName + ".spec"},
		},
		{
			name:             "no repository",
			deploymentScript: util.HelmChartDeploymentScriptType,
			lang:             "go",
			wantErr:          "spec.repository is not set",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(util.AssetsDirEnv, "../../../../build")

			c := &codebaseApi.Codebase{
				ObjectMeta: metaV1.ObjectMeta{Name: fakeName, Namespace: fakeNamespace},
				Spec: codebaseApi.CodebaseSpec{
					Type:             util.Application,
					Strategy:         codebaseApi.Clone,
					Repository:       tt.repository,
					DeploymentScript: tt.deploymentScript,
					Lang:             tt.lang,
				},
			}

			scheme := runtime.NewScheme()
			require.NoError(t, coreV1.AddToScheme(scheme))

			fakeCl := fake.NewClientBuilder().WithScheme(scheme).WithRuntimeObjects(&coreV1.ConfigMap{
				ObjectMeta: metaV1.ObjectMeta{Name: platform.KrciConfigMap, Namespace: fakeNamespace},
			}).Build()

			wd := t.TempDir()
			err := PrepareTemplates(context.Background(), fakeCl, c, wd)

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}

			require.NoError(t, err)

			require.NoError(t, filepath.WalkDir(wd, func(file string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}

				content, err := os.ReadFile(file)
				if err != nil {
					return err
				}

				assert.NotContains(t, string(content), "clone-user", file)
				assert.NotContains(t, string(content), "s3cret", file)

				return nil
			}))

			for _, file := range tt.wantURLIn {
				content, err := os.ReadFile(filepath.Join(wd, file))
				require.NoError(t, err)
				assert.Contains(t, string(content), sourceURL, file)
			}
		})
	}
}

func TestGetProjectUrl_ShouldPass(t *testing.T) {
	c := &codebaseApi.Codebase{
		Spec: codebaseApi.CodebaseSpec{
			Type:       util.Application,
			Strategy:   util.ImportStrategy,
			GitUrlPath: "/fake/repo.git",
			GitServer:  fakeName,
		},
	}
	gs := &codebaseApi.GitServer{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      fakeName,
			Namespace: fakeNamespace,
		},
		Spec: codebaseApi.GitServerSpec{
			URL: "https://git.example.com:8443",
		},
	}

	scheme := runtime.NewScheme()
	scheme.AddKnownTypes(codebaseApi.GroupVersion, c, gs)

	fakeCl := fake.NewClientBuilder().WithScheme(scheme).WithRuntimeObjects(c, gs).Build()

	url, err := getProjectUrl(context.Background(), fakeCl, &c.Spec, fakeNamespace)
	assert.NoError(t, err)
	assert.Equal(t, "https://git.example.com:8443/fake/repo.git", url)
}

func TestGetProjectUrl_RefusedURL(t *testing.T) {
	gs := &codebaseApi.GitServer{
		ObjectMeta: metaV1.ObjectMeta{Name: fakeName, Namespace: fakeNamespace},
		Spec:       codebaseApi.GitServerSpec{URL: "https://bot:s3cret@git.example.com"},
	}

	scheme := runtime.NewScheme()
	require.NoError(t, codebaseApi.AddToScheme(scheme))

	fakeCl := fake.NewClientBuilder().WithScheme(scheme).WithObjects(gs).Build()

	url, err := getProjectUrl(context.Background(), fakeCl, &codebaseApi.CodebaseSpec{
		Strategy:   codebaseApi.Import,
		GitUrlPath: "/fake/repo.git",
		GitServer:  fakeName,
	}, fakeNamespace)

	require.EqualError(t, err, gs.CheckURL().Error())
	assert.Empty(t, url)
}

func TestGetProjectUrl_ShouldFailToGetGitServer(t *testing.T) {
	c := &codebaseApi.Codebase{
		Spec: codebaseApi.CodebaseSpec{
			Type:       util.Application,
			Strategy:   util.ImportStrategy,
			GitUrlPath: "/fake/repo.git",
			GitServer:  fakeName,
		},
	}

	scheme := runtime.NewScheme()
	scheme.AddKnownTypes(codebaseApi.GroupVersion, c)

	fakeCl := fake.NewClientBuilder().WithScheme(scheme).WithRuntimeObjects(c).Build()

	url, err := getProjectUrl(context.Background(), fakeCl, &c.Spec, fakeNamespace)
	assert.Error(t, err)
	assert.Empty(t, url)

	assert.Contains(t, err.Error(), "failed to get git server")
}

func TestGetProjectUrl_ShouldFailWithUnsupportedStrategy(t *testing.T) {
	c := &codebaseApi.Codebase{
		Spec: codebaseApi.CodebaseSpec{
			Type:     util.Application,
			Strategy: "fake",
		},
	}

	scheme := runtime.NewScheme()
	scheme.AddKnownTypes(codebaseApi.GroupVersion, c)

	fakeCl := fake.NewClientBuilder().WithScheme(scheme).WithRuntimeObjects(c).Build()

	url, err := getProjectUrl(context.Background(), fakeCl, &c.Spec, fakeNamespace)
	assert.Error(t, err)
	assert.Empty(t, url)

	assert.Contains(t, err.Error(), "failed to get project url, caused by the unsupported strategy")
}

func TestGetProjectUrl_CloneSourceURLWithAtSign(t *testing.T) {
	tests := []struct {
		name string
		url  string
		want string
	}{
		{
			name: "at sign in the path",
			url:  "https://git.example.com/outside/app@v2.git",
			want: "https://git.example.com/outside/app@v2.git",
		},
		{
			name: "at sign in the query",
			url:  "https://git.example.com/outside/app.git?owner=a@example.com",
			want: "https://git.example.com/outside/app.git?owner=a@example.com",
		},
		{
			name: "token with a slash",
			url:  "https://fake/s3cret@git.example.com/outside/app.git",
			want: "https://git.example.com/outside/app.git",
		},
		{
			name: "password that starts with a slash",
			url:  "https://clone-user:/s3cret@git.example.com/outside/app.git",
			want: "https://git.example.com/outside/app.git",
		},
		{
			name: "password with digits before a slash",
			url:  "https://clone-user:12/s3cret@git.example.com/outside/app.git",
			want: "https://git.example.com/outside/app.git",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := getProjectUrl(context.Background(), nil, &codebaseApi.CodebaseSpec{
				Strategy:   codebaseApi.Clone,
				Repository: &codebaseApi.Repository{Url: tt.url},
			}, fakeNamespace)

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
