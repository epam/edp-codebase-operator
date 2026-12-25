package v2

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-logr/logr/funcr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	ctrl "sigs.k8s.io/controller-runtime"
)

func TestCLIGitProvider_Clone_URLUserInfoNotPrinted(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)

	for name, repoURL := range map[string]string{
		"server error":      strings.Replace(srv.URL, "http://", "http://s3cretuser:s3cret@", 1) + "/o/a.git",
		"slash in password": "http://user:pa/s3cret@host.invalid/o/a.git",
		"space in password": "http://user:pa s3cret@host.invalid/o/a.git",
	} {
		t.Run(name, func(t *testing.T) {
			var logs strings.Builder

			logger := funcr.New(func(prefix, args string) { fmt.Fprintln(&logs, prefix, args) }, funcr.Options{})

			err := NewCLIGitProvider(Config{}).Clone(
				ctrl.LoggerInto(context.Background(), logger), repoURL, filepath.Join(t.TempDir(), "clone"))

			require.Error(t, err)
			assert.NotContains(t, err.Error(), "s3cret")
			assert.NotContains(t, logs.String(), "s3cret")
		})
	}
}

func TestCLIGitProvider_redact_URLUserInfo(t *testing.T) {
	p := NewCLIGitProvider(Config{})

	assert.Equal(t,
		"fatal: unable to access 'https://git.example.com/o/a.git/' and HTTP://git.example.com",
		p.redact("fatal: unable to access 'https://user:p@ss@git.example.com/o/a.git/' and HTTP://token@git.example.com"),
	)
	assert.Equal(t, "see https://git.example.com/a@b", p.redact("see https://git.example.com/a@b"))
}
