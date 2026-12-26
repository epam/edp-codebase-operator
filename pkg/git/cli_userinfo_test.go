package v2

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-logr/logr/funcr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	ctrl "sigs.k8s.io/controller-runtime"

	"github.com/epam/edp-codebase-operator/v2/pkg/git/gittest"
)

func TestCLIGitProvider_Clone_URLUserInfoNotPrinted(t *testing.T) {
	srv := gittest.NewServer(t, nil, nil)
	srv.Handle("/broken/", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))

	for name, repoURL := range map[string]string{
		"server error":       strings.Replace(srv.URL, "://", "://s3cretuser:s3cret@", 1) + "/broken/a.git",
		"unreachable server": "https://s3cretuser:s3cret@127.0.0.1:1/o/a.git",
		"slash in password":  "https://user:pa/s3cret@host.invalid/o/a.git",
		"space in password":  "https://user:pa s3cret@host.invalid/o/a.git",
	} {
		t.Run(name, func(t *testing.T) {
			assertUserInfoNotPrinted(t, func(ctx context.Context) error {
				return NewCLIGitProvider(Config{}).Clone(ctx, repoURL, filepath.Join(t.TempDir(), "clone"))
			})
		})
	}
}

func TestCLIGitProvider_OriginUserInfoNotPrinted(t *testing.T) {
	git := NewCLIGitProvider(Config{})

	for name, operation := range map[string]func(ctx context.Context, directory string) error{
		"Checkout": func(ctx context.Context, directory string) error {
			return git.Checkout(ctx, directory, "main", true)
		},
		"CheckoutRemoteBranch": func(ctx context.Context, directory string) error {
			return git.CheckoutRemoteBranch(ctx, directory, "main")
		},
		"FetchObjects": func(ctx context.Context, directory string) error {
			return git.FetchObjects(ctx, directory, "refs/heads/main")
		},
		"Push": func(ctx context.Context, directory string) error {
			return git.Push(ctx, directory)
		},
	} {
		t.Run(name, func(t *testing.T) {
			directory := t.TempDir()
			gittest.Run(t, "init", "--quiet", "-b", "main", directory)

			assertUserInfoNotPrinted(t, func(ctx context.Context) error {
				require.NoError(t, git.AddRemoteLink(ctx, directory, "https://user:pa/s3cret@host.invalid/o/a.git"))

				return operation(ctx, directory)
			})
		})
	}
}

func assertUserInfoNotPrinted(t *testing.T, operation func(ctx context.Context) error) {
	t.Helper()

	var logs strings.Builder

	logger := funcr.New(func(prefix, args string) { fmt.Fprintln(&logs, prefix, args) }, funcr.Options{})

	err := operation(ctrl.LoggerInto(context.Background(), logger))

	require.ErrorContains(t, err, "a.git", "the error names the repository")
	assert.NotContains(t, err.Error(), "s3cret")
	assert.NotContains(t, logs.String(), "s3cret")
}

func TestCLIGitProvider_Clone_RefusesRedirectToHTTP(t *testing.T) {
	var requests atomic.Int32

	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(plain.Close)

	srv := gittest.NewServer(t, nil, nil)
	srv.Handle("/moved/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, plain.URL+r.URL.RequestURI(), http.StatusFound)
	}))

	err := NewCLIGitProvider(Config{Username: "bot", Token: "tkn"}).
		Clone(context.Background(), srv.URL+"/moved/app.git", filepath.Join(t.TempDir(), "clone"))

	require.Error(t, err)
	assert.NotEmpty(t, srv.Requests("/moved/"))
	assert.Zero(t, requests.Load(), "the HTTP server got a request")
}

func TestCLIGitProvider_redact_URLUserInfo(t *testing.T) {
	p := NewCLIGitProvider(Config{})

	assert.Equal(t,
		"fatal: unable to access 'https://git.example.com/o/a.git/' and HTTP://git.example.com",
		p.redact("fatal: unable to access 'https://user:p@ss@git.example.com/o/a.git/' and HTTP://token@git.example.com"),
	)
	assert.Equal(t, "see https://git.example.com/a@b", p.redact("see https://git.example.com/a@b"))
}
