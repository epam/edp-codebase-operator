package v2

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/epam/edp-codebase-operator/v2/pkg/git/gittest"
)

const (
	redirectGitHost = "https://git.example.com"
	redirectUser    = "bot"
	// net/url refuses a "^" in the user-info. git accepts it.
	redirectUserInfo = redirectUser + ":fa^ke%2Dpassword@"
	redirectPassword = "fa^ke-password"
)

var redirectOperations = map[string]func(ctx context.Context, git *CLIGitProvider, repoURL, directory string) error{
	"Clone": func(ctx context.Context, git *CLIGitProvider, repoURL, directory string) error {
		return git.Clone(ctx, repoURL, filepath.Join(directory, "clone"))
	},
	"CheckoutRemoteBranch": func(ctx context.Context, git *CLIGitProvider, _, directory string) error {
		return git.CheckoutRemoteBranch(ctx, directory, "main")
	},
	"FetchObjects": func(ctx context.Context, git *CLIGitProvider, _, directory string) error {
		return git.FetchObjects(ctx, directory, "refs/heads/main")
	},
	"Push": func(ctx context.Context, git *CLIGitProvider, _, directory string) error {
		return git.Push(ctx, directory, "refs/heads/feature:refs/heads/feature")
	},
}

var redirectCredentials = map[string]func(repoURL string) (Config, string){
	"token": func(repoURL string) (Config, string) {
		return Config{Username: redirectUser, Token: redirectToken}, repoURL
	},
	"user-info": func(repoURL string) (Config, string) {
		return Config{}, strings.Replace(repoURL, "://", "://"+redirectUserInfo, 1)
	},
}

func newRedirectServer(t *testing.T, private bool) *gittest.Server {
	t.Helper()

	srv := gittest.NewServer(t, func(r gittest.Request) bool {
		return !private || r.User == redirectUser && (r.Token == redirectToken || r.Token == redirectPassword)
	}, nil)

	bare := srv.InitBare(t, "base/app.git", "0")
	gittest.Run(t, "-C", newRedirectWorkTree(t, "file://"+bare), "push", "--quiet", "origin", "main")

	return srv
}

func newRedirectWorkTree(t *testing.T, origin string) string {
	t.Helper()

	directory := t.TempDir()
	gittest.Run(t, "init", "--quiet", "-b", "main", directory)
	gittest.Run(t, "-C", directory, "remote", "add", "origin", origin)
	gittest.CommitBlob(t, directory, "a", 10)
	gittest.Run(t, "-C", directory, "branch", "feature")

	return directory
}

func proxyHosts(t *testing.T, servers map[string]*gittest.Server) {
	t.Helper()

	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		srv, ok := servers[r.Host]
		if r.Method != http.MethodConnect || !ok {
			w.WriteHeader(http.StatusForbidden)

			return
		}

		remote, err := net.Dial("tcp", strings.TrimPrefix(srv.URL, "https://"))
		if !assert.NoError(t, err) {
			return
		}

		defer func() { _ = remote.Close() }()

		local, _, err := http.NewResponseController(w).Hijack()
		if !assert.NoError(t, err) {
			return
		}

		defer func() { _ = local.Close() }()

		_, _ = io.WriteString(local, "HTTP/1.1 200 OK\r\n\r\n")

		go func() {
			_, _ = io.Copy(remote, local)
			_ = remote.Close()
		}()

		_, _ = io.Copy(local, remote)
	}))
	t.Cleanup(proxy.Close)

	for _, name := range []string{"HTTPS_PROXY", "https_proxy"} {
		t.Setenv(name, proxy.URL)
	}

	for _, name := range []string{"NO_PROXY", "no_proxy"} {
		t.Setenv(name, "")
	}
}

func redirectTo(newBase, oldBase string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, newBase+strings.TrimPrefix(r.URL.RequestURI(), oldBase), http.StatusMovedPermanently)
	})
}

func TestCLIGitProvider_CredentialStaysOnHost(t *testing.T) {
	for targetName, target := range map[string]string{
		"another host": "https://other.example.com",
		"another port": redirectGitHost + ":8443",
	} {
		for credentialName, withCredential := range redirectCredentials {
			if credentialName == "user-info" && targetName == "another port" {
				continue
			}

			for operationName, operation := range redirectOperations {
				t.Run(operationName+"/"+credentialName+"/"+targetName, func(t *testing.T) {
					other := newRedirectServer(t, false)
					srv := gittest.NewServer(t, nil, nil)
					srv.Handle("/moved@v1/", redirectTo(target+"/base", "/moved@v1"))

					targetURL, err := url.Parse(target)
					require.NoError(t, err)

					targetHost := targetURL.Host
					if targetURL.Port() == "" {
						targetHost += ":443"
					}

					proxyHosts(t, map[string]*gittest.Server{"git.example.com:443": srv, targetHost: other})

					config, repoURL := withCredential(redirectGitHost + "/moved@v1/app.git")
					directory := newRedirectWorkTree(t, repoURL)

					err = operation(context.Background(), NewCLIGitProvider(config), repoURL, directory)

					assert.NotEmpty(t, srv.Requests("/moved@v1/"))
					assert.Empty(t, other.Requests("/"), "the second server got a request")
					require.ErrorContains(t, err, "failed to request "+redirectGitHost+"/moved@v1/app.git: "+
						"refused the redirect from "+redirectGitHost+" to "+target)
					assert.NotContains(t, err.Error(), redirectToken)
					assert.NotContains(t, err.Error(), redirectUser)
					assert.NotContains(t, err.Error(), "ke%2Dpassword")
				})
			}
		}
	}
}

func TestCLIGitProvider_CredentialOnSameHost(t *testing.T) {
	for name, path := range map[string]string{
		"address with .git":                "/base/app.git",
		"address without .git":             "/base/app",
		"renamed repository":               "/old/app.git",
		"renamed repository, .git missing": "/no-suffix/app",
		"other clients go to a sign-in":    "/git-only/app.git",
	} {
		for credentialName, withCredential := range redirectCredentials {
			t.Run(name+"/"+credentialName, func(t *testing.T) {
				srv := newRedirectServer(t, true)
				srv.Handle("/old/", redirectTo("/base", "/old"))
				srv.Handle("/no-suffix/", redirectTo("/base/app.git", "/no-suffix/app"))
				srv.Handle("/git-only/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if !strings.HasPrefix(r.UserAgent(), "git/") {
						http.Redirect(w, r, "/login", http.StatusFound)

						return
					}

					redirectTo("/base", "/git-only").ServeHTTP(w, r)
				}))

				config, repoURL := withCredential(srv.URL + path)
				git := NewCLIGitProvider(config)
				directory := filepath.Join(t.TempDir(), "clone")

				require.NoError(t, git.Clone(context.Background(), repoURL, directory))
				assert.Equal(t, repoURL, gittest.Run(t, "-C", directory, "config", "remote.origin.url"))

				require.NoError(t, git.CheckoutRemoteBranch(context.Background(), directory, "main"))
				require.NoError(t, git.FetchObjects(context.Background(), directory, "refs/heads/main"))

				gittest.CommitBlob(t, directory, "b", 10)
				require.NoError(t, git.Push(context.Background(), directory))
				assert.Equal(t,
					gittest.Refs(t, directory), gittest.Refs(t, filepath.Join(srv.Root, "base", "app.git")),
				)
			})
		}
	}
}

func TestCLIGitProvider_Clone_WithoutCredentialFollowsRedirectToAnotherHost(t *testing.T) {
	other := newRedirectServer(t, false)
	srv := gittest.NewServer(t, nil, nil)
	srv.Handle("/moved@v1/", redirectTo("https://other.example.com/base", "/moved@v1"))

	proxyHosts(t, map[string]*gittest.Server{"git.example.com:443": srv, "other.example.com:443": other})

	err := NewCLIGitProvider(Config{}).
		Clone(context.Background(), redirectGitHost+"/moved@v1/app.git", filepath.Join(t.TempDir(), "clone"))

	require.NoError(t, err)
	assert.NotEmpty(t, other.Requests("/base/app.git"))
}

func TestCLIGitProvider_Clone_GitRunsAfterFailedAddressRequest(t *testing.T) {
	var requests atomic.Int32

	source := newRedirectServer(t, false)
	srv := gittest.NewServer(t, func(gittest.Request) bool {
		if requests.Add(1) == 1 {
			panic(http.ErrAbortHandler)
		}

		return true
	}, nil)

	require.NoError(t, os.CopyFS(srv.Root, os.DirFS(source.Root)))

	err := NewCLIGitProvider(Config{Username: redirectUser, Token: redirectToken}).
		Clone(context.Background(), srv.URL+"/base/app.git", filepath.Join(t.TempDir(), "clone"))

	require.NoError(t, err)
}

func TestCLIGitProvider_Clone_ErrorOfServerWithToken(t *testing.T) {
	srv := gittest.NewServer(t, nil, nil)
	srv.Handle("/old/", redirectTo("", "/old"))

	for prefix, status := range map[string]int{
		"/unauthorized/": http.StatusUnauthorized,
		"/missing/":      http.StatusNotFound,
		"/broken/":       http.StatusBadGateway,
	} {
		srv.Handle(prefix, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
		}))
	}

	srv.Handle("/sign-in/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/login?state=s3cret", http.StatusFound)
	}))

	for name, tt := range map[string]struct {
		path      string
		wantError string
	}{
		"401": {
			path:      "/unauthorized/app.git",
			wantError: "could not read Username for '" + srv.URL + "'",
		},
		"404": {
			path:      "/missing/app.git",
			wantError: "repository '" + srv.URL + "/missing/app.git/' not found",
		},
		"502": {
			path:      "/broken/app.git",
			wantError: "The requested URL returned error: 502",
		},
		"404 after a redirect": {
			path:      "/old/missing/app.git",
			wantError: "repository '" + srv.URL + "/missing/app.git/' not found",
		},
		"redirect to a sign-in page": {
			path:      "/sign-in/app.git",
			wantError: "refused the redirect from " + srv.URL + ": the new address is not a Git repository",
		},
		"address that is not valid": {
			path:      "/%zz/app.git",
			wantError: "fatal: unable to access '" + srv.URL + "/%zz/app.git/'",
		},
	} {
		t.Run(name, func(t *testing.T) {
			err := NewCLIGitProvider(Config{Username: redirectUser, Token: redirectToken}).
				Clone(context.Background(), srv.URL+tt.path, filepath.Join(t.TempDir(), "clone"))

			require.ErrorContains(t, err, tt.wantError)
			assert.NotContains(t, err.Error(), redirectToken)
			assert.NotContains(t, err.Error(), "s3cret")
		})
	}
}
