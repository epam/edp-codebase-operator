package chain

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/go-logr/logr/funcr"
	"github.com/stretchr/testify/assert"
	testify "github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	gitproviderv2 "github.com/epam/edp-codebase-operator/v2/pkg/git"
	gitmocks "github.com/epam/edp-codebase-operator/v2/pkg/git/mocks"
	"github.com/epam/edp-codebase-operator/v2/pkg/util"
)

func TestPutProject_ServeRequest_CloneSourceURL(t *testing.T) {
	const rule = "spec.repository.url must start with https://"

	tests := []struct {
		name    string
		url     string
		empty   bool
		refused bool
	}{
		{name: "ssh scheme", url: "ssh://user:s3cret@git.example.com/o/a.git", refused: true},
		{name: "ssh scheme, empty project", url: "ssh://user:s3cret@git.example.com/o/a.git", empty: true, refused: true},
		{name: "http", url: "http://user:s3cret@git.example.com/o/a.git", refused: true},
		{name: "no repository", refused: true},
		{name: "https with a slash in the password", url: "https://user:pa/s3cret@git.example.com/o/a.git"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(util.WorkDirEnv, t.TempDir())

			codebase := &codebaseApi.Codebase{
				ObjectMeta: metav1.ObjectMeta{Name: "test-app", Namespace: "default"},
				Spec: codebaseApi.CodebaseSpec{
					Strategy:      codebaseApi.Clone,
					EmptyProject:  tt.empty,
					GitServer:     "gitlab",
					GitUrlPath:    "/owner/app",
					DefaultBranch: "main",
				},
			}
			if tt.url != "" {
				codebase.Spec.Repository = &codebaseApi.Repository{Url: tt.url}
			}

			k8sClient := fake.NewClientBuilder().
				WithScheme(modeTestScheme(t)).
				WithObjects(codebase, &codebaseApi.GitServer{
					ObjectMeta: metav1.ObjectMeta{Name: "gitlab", Namespace: "default"},
				}).
				WithStatusSubresource(codebase).
				Build()

			git := gitmocks.NewMockGit(t)
			if tt.empty {
				git.On("Init", testify.Anything, testify.Anything).Return(nil)
				git.On("Commit", testify.Anything, testify.Anything, testify.Anything, testify.Anything).Return(nil)
				git.On("GetCurrentBranchName", testify.Anything, testify.Anything).Return("main", nil).Maybe()
			}

			if !tt.refused {
				git.On("Clone", testify.Anything, tt.url, testify.Anything).Return(errors.New("clone failed"))
			}

			var logs strings.Builder

			logger := funcr.New(func(prefix, args string) { fmt.Fprintln(&logs, prefix, args) }, funcr.Options{})

			h := NewPutProject(k8sClient, nil, nil, func(gitproviderv2.Config) gitproviderv2.Git { return git })

			err := h.ServeRequest(ctrl.LoggerInto(context.Background(), logger), codebase)

			require.Error(t, err)
			assert.NotContains(t, err.Error(), "s3cret")
			assert.NotContains(t, codebase.Status.DetailedMessage, "s3cret")
			assert.NotContains(t, logs.String(), "s3cret")

			if tt.refused {
				assert.Contains(t, codebase.Status.DetailedMessage, "codebase test-app: "+rule)
			} else {
				assert.NotContains(t, err.Error(), rule)
			}
		})
	}
}
