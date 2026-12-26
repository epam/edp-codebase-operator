package webhook

import (
	"context"
	"testing"

	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	v1 "k8s.io/api/admission/v1"
	metaV1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
)

const cloneSourceURLRule = "spec.repository.url must start with https://"

func cloneCodebase(strategy codebaseApi.Strategy, repository *codebaseApi.Repository) *codebaseApi.Codebase {
	return &codebaseApi.Codebase{
		ObjectMeta: metaV1.ObjectMeta{Name: "app", Namespace: "default"},
		Spec: codebaseApi.CodebaseSpec{
			GitServer:  "git",
			GitUrlPath: "/owner/app",
			Strategy:   strategy,
			Repository: repository,
			Lang:       "java",
			Versioning: codebaseApi.Versioning{Type: codebaseApi.VersioningTypDefault},
		},
	}
}

func cloneURLWebhook(t *testing.T) (*CodebaseValidationWebhook, context.Context) {
	t.Helper()

	scheme := runtime.NewScheme()
	require.NoError(t, codebaseApi.AddToScheme(scheme))

	ctx := admission.NewContextWithRequest(context.Background(), admission.Request{
		AdmissionRequest: v1.AdmissionRequest{Name: "app", Namespace: "default"},
	})

	return NewCodebaseValidationWebhook(fake.NewClientBuilder().WithScheme(scheme).Build(), logr.Discard()), ctx
}

func TestCodebaseValidationWebhook_ValidateCreate_CloneSourceURL(t *testing.T) {
	t.Parallel()

	const (
		ssh   = "git@git.example.com:o/a.git"
		clone = codebaseApi.Clone
	)

	repo := func(url string) *codebaseApi.Repository { return &codebaseApi.Repository{Url: url} }

	tests := []struct {
		name       string
		strategy   codebaseApi.Strategy
		repository *codebaseApi.Repository
		wantErr    bool
	}{
		{name: "http", strategy: clone, repository: repo("http://u:s3cret@git.example.com/o/a.git"), wantErr: true},
		{name: "https", strategy: clone, repository: repo("https://git.example.com/o/a.git")},
		{name: "ssh scheme", strategy: clone, repository: repo("ssh://u:s3cret@git.example.com/o/a.git"), wantErr: true},
		{name: "scp syntax", strategy: clone, repository: repo(ssh), wantErr: true},
		{name: "git scheme", strategy: clone, repository: repo("git://git.example.com/o/a.git"), wantErr: true},
		{name: "no scheme", strategy: clone, repository: repo("git.example.com/o/a.git"), wantErr: true},
		{name: "empty URL", strategy: clone, repository: repo(""), wantErr: true},
		{name: "no repository", strategy: clone, wantErr: true},
		{name: "create strategy", strategy: codebaseApi.Create, repository: repo(ssh)},
		{name: "import strategy", strategy: codebaseApi.Import, repository: repo(ssh)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			webhook, ctx := cloneURLWebhook(t)

			_, err := webhook.ValidateCreate(ctx, cloneCodebase(tt.strategy, tt.repository))

			if !tt.wantErr {
				require.NoError(t, err)

				return
			}

			require.ErrorContains(t, err, cloneSourceURLRule)
			assert.NotContains(t, err.Error(), "s3cret")
		})
	}
}

func TestCodebaseValidationWebhook_ValidateUpdate_CloneSourceURL(t *testing.T) {
	t.Parallel()

	const (
		oldSSH  = "git@git.example.com:o/a"
		oldHTTP = "http://user:s3cret@git.example.com/o/a.git"
		https   = "https://git.example.com/o/a.git"
	)

	tests := []struct {
		name    string
		old     codebaseApi.Strategy
		oldURL  string
		newURL  string
		wantErr bool
	}{
		{name: "same SSH URL", oldURL: oldSSH, newURL: oldSSH},
		{name: "operator adds the .git suffix", oldURL: oldSSH, newURL: oldSSH + ".git"},
		{name: "operator removes a doubled .git suffix", oldURL: oldSSH + ".git.git", newURL: oldSSH + ".git"},
		{name: "SSH to HTTPS", oldURL: oldSSH, newURL: https},
		{name: "SSH to other SSH", oldURL: oldSSH, newURL: "ssh://user:s3cret@git.example.com/o/b.git", wantErr: true},
		{name: "same SSH URL, import to clone", old: codebaseApi.Import, oldURL: oldSSH, newURL: oldSSH, wantErr: true},
		{name: "HTTPS to SSH", oldURL: https, newURL: oldSSH, wantErr: true},
		{name: "same HTTP URL", oldURL: oldHTTP, newURL: oldHTTP},
		{name: "HTTP to HTTPS", oldURL: oldHTTP, newURL: https},
		{name: "HTTPS to HTTP", oldURL: https, newURL: oldHTTP, wantErr: true},
		{name: "same HTTP URL, create to clone", old: codebaseApi.Create, oldURL: oldHTTP, newURL: oldHTTP, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			webhook, ctx := cloneURLWebhook(t)

			oldStrategy := tt.old
			if oldStrategy == "" {
				oldStrategy = codebaseApi.Clone
			}

			_, err := webhook.ValidateUpdate(ctx,
				cloneCodebase(oldStrategy, &codebaseApi.Repository{Url: tt.oldURL}),
				cloneCodebase(codebaseApi.Clone, &codebaseApi.Repository{Url: tt.newURL}),
			)

			if !tt.wantErr {
				require.NoError(t, err)

				return
			}

			require.ErrorContains(t, err, cloneSourceURLRule)
			assert.NotContains(t, err.Error(), "s3cret")
		})
	}
}
