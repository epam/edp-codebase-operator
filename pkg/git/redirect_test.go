package v2

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/epam/edp-codebase-operator/v2/pkg/git/gittest"
	"github.com/epam/edp-codebase-operator/v2/pkg/testutils"
)

const redirectToken = "fake-token"

func mainAdvertisement(t *testing.T, r *http.Request) []byte {
	t.Helper()

	return buildAdvertisement(
		t, r.URL.Query().Get("service"), map[string]string{"refs/heads/main": testMasterHash}, nil, testMasterHash,
	)
}

func TestGitProvider_RefusesRedirectToHTTP(t *testing.T) {
	createBranch := func(ctx context.Context, git *GitProvider, repoURL string) error {
		return git.CreateRemoteBranchViaRefUpdate(ctx, repoURL, "feature", "main")
	}

	tests := map[string]struct {
		// redirected is a part of the request URI. The empty string redirects each request.
		redirected string
		run        func(ctx context.Context, git *GitProvider, repoURL string) error
	}{
		"CheckPermissions": {
			run: func(ctx context.Context, git *GitProvider, repoURL string) error {
				return git.CheckPermissions(ctx, repoURL)
			},
		},
		"ListRemoteBranches": {
			run: func(ctx context.Context, git *GitProvider, repoURL string) error {
				_, err := git.ListRemoteBranches(ctx, repoURL)

				return err
			},
		},
		"ResolveRemoteReference": {
			run: func(ctx context.Context, git *GitProvider, repoURL string) error {
				_, err := git.ResolveRemoteReference(ctx, repoURL, "main")

				return err
			},
		},
		"ListRemoteReferences": {
			run: func(ctx context.Context, git *GitProvider, repoURL string) error {
				_, err := git.ListRemoteReferences(ctx, repoURL)

				return err
			},
		},
		"CreateRemoteBranchViaRefUpdate, references": {
			redirected: "?service=git-receive-pack",
			run:        createBranch,
		},
		"CreateRemoteBranchViaRefUpdate, reference update": {
			redirected: "/git-receive-pack",
			run:        createBranch,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			var plainRequests atomic.Int32

			plain := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				plainRequests.Add(1)
			}))
			t.Cleanup(plain.Close)

			srv := gittest.NewServer(t, nil, nil)
			srv.Handle("/moved/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !strings.Contains(r.URL.RequestURI(), tt.redirected) {
					_, _ = w.Write(mainAdvertisement(t, r))

					return
				}

				location := strings.Replace(plain.URL, "://", "://usr:s3cret@", 1) + r.URL.RequestURI()
				http.Redirect(w, r, location, http.StatusTemporaryRedirect)
			}))

			err := tt.run(
				context.Background(),
				NewGitProvider(Config{Username: "bot", Token: redirectToken}),
				srv.URL+"/moved/app.git",
			)

			assert.Zero(t, plainRequests.Load(), "the HTTP server got a request")
			require.ErrorContains(t, err, "refused the redirect from "+srv.URL+" to "+plain.URL)

			for _, secret := range []string{redirectToken, "usr", "s3cret"} {
				assert.NotContains(t, err.Error(), secret)
			}
		})
	}
}

func TestGitProvider_RedirectToHTTPS(t *testing.T) {
	const gitHost = "git.example.com"

	tests := map[string]struct {
		location   string
		wantTokens []string
		wantError  string
	}{
		"same host and port": {
			location:   "https://" + gitHost + ":443",
			wantTokens: []string{redirectToken, redirectToken, redirectToken},
		},
		"another port of the host": {
			location:  "https://" + gitHost + ":8443",
			wantError: "refused the redirect from https://git.example.com to https://git.example.com:8443",
		},
		"subdomain of the host": {
			location:  "https://sub." + gitHost,
			wantError: "refused the redirect from https://git.example.com to https://sub.git.example.com",
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			var tokens []string

			transport := testutils.NewHTTPSTransport(t, func(w http.ResponseWriter, r *http.Request) {
				if !strings.HasPrefix(r.URL.Path, "/moved/") {
					http.Redirect(w, r, tt.location+"/moved"+r.URL.RequestURI(), http.StatusMovedPermanently)

					return
				}

				_, token, _ := r.BasicAuth()
				tokens = append(tokens, token)

				if r.Method == http.MethodPost {
					assert.NoError(t, okReportStatus().Encode(w))

					return
				}

				_, _ = w.Write(mainAdvertisement(t, r))
			})

			defaultTransport := http.DefaultTransport
			http.DefaultTransport = transport

			t.Cleanup(func() { http.DefaultTransport = defaultTransport })

			err := NewGitProvider(Config{Username: "bot", Token: redirectToken}).
				CreateRemoteBranchViaRefUpdate(context.Background(), "https://"+gitHost+"/o/app.git", "feature", "main")

			assert.Equal(t, tt.wantTokens, tokens)

			if tt.wantError != "" {
				require.ErrorContains(t, err, tt.wantError)

				return
			}

			require.NoError(t, err)
		})
	}
}
