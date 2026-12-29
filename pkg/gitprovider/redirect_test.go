package gitprovider

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-resty/resty/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	"github.com/epam/edp-codebase-operator/v2/pkg/testutils"
)

const movedPath = "/moved"

var redirectProviders = []string{
	codebaseApi.GitProviderGithub,
	codebaseApi.GitProviderGitlab,
	codebaseApi.GitProviderBitbucket,
}

var writeAnswers = map[string]string{
	codebaseApi.GitProviderGithub:    `{"id":7}`,
	codebaseApi.GitProviderGitlab:    `{"id":7}`,
	codebaseApi.GitProviderBitbucket: `{"uuid":"{7}","url":"https://hook.example.com"}`,
}

// providerWithTransport uses http.DefaultTransport for Bitbucket: the caller must not be a parallel test.
func providerWithTransport(t *testing.T, name string, transport *http.Transport) (GitProvider, *url.URL) {
	t.Helper()

	defaultTransport := http.DefaultTransport
	http.DefaultTransport = transport

	t.Cleanup(func() { http.DefaultTransport = defaultTransport })

	gitServer := gitServerFor(name)

	provider, err := NewProvider(gitServer, resty.New().SetTransport(transport), checkToken)
	require.NoError(t, err)

	rawAPIURL, err := gitServer.GetAPIURL()
	require.NoError(t, err)

	apiURL, err := url.Parse(rawAPIURL)
	require.NoError(t, err)

	return provider, apiURL
}

func TestGitProvider_RefusesRedirect(t *testing.T) {
	targets := map[string]string{
		"HTTP on the same host": "http://usr:s3cret@{git-host}/moved",
		"HTTP on another host":  "http://usr:s3cret@other.example.com/moved",
		"HTTPS on another host": "https://usr:s3cret@other.example.com/moved",
	}

	operations := map[string]struct {
		status int
		run    func(provider GitProvider, apiURL string) error
	}{
		"read": {
			status: http.StatusFound,
			run: func(provider GitProvider, apiURL string) error {
				_, err := provider.GetWebHooks(context.Background(), apiURL, checkToken, "o/r")

				return err
			},
		},
		"create webhook": {
			status: http.StatusTemporaryRedirect,
			run: func(provider GitProvider, apiURL string) error {
				_, err := provider.CreateWebHook(
					context.Background(), apiURL, checkToken, "o/r", "hook-secret", "https://hook.example.com", false,
				)

				return err
			},
		},
	}

	for _, name := range redirectProviders {
		for targetName, target := range targets {
			for operationName, operation := range operations {
				t.Run(name+"/"+operationName+"/"+targetName, func(t *testing.T) {
					var gitHostRequests, otherRequests atomic.Int32

					other := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { otherRequests.Add(1) })
					otherHTTP := httptest.NewServer(other)
					t.Cleanup(otherHTTP.Close)

					otherHTTPS := testutils.NewHTTPSTransport(t, other)

					var location string

					transport := testutils.NewHTTPSTransport(t, func(w http.ResponseWriter, r *http.Request) {
						gitHostRequests.Add(1)

						_, _ = io.Copy(io.Discard, r.Body)

						w.Header().Set("Location", location)
						w.WriteHeader(operation.status)
					})

					provider, apiURL := providerWithTransport(t, name, transport)
					location = strings.ReplaceAll(target, "{git-host}", apiURL.Hostname())

					dialGitHost := transport.DialContext
					transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
						switch addr {
						case apiURL.Hostname() + ":443":
							return dialGitHost(ctx, network, addr)
						case "other.example.com:443":
							return otherHTTPS.DialContext(ctx, network, addr)
						default:
							return (&net.Dialer{}).DialContext(ctx, network, otherHTTP.Listener.Addr().String())
						}
					}

					err := operation.run(provider, apiURL.String())

					assert.Zero(t, otherRequests.Load(), "the second server got a request")
					require.ErrorContains(t, err, "refused the redirect from https://"+apiURL.Host+" to ")
					assert.EqualValues(t, 1, gitHostRequests.Load())

					for _, secret := range []string{checkToken, "hook-secret", "usr", "s3cret"} {
						assert.NotContains(t, err.Error(), secret)
					}
				})
			}
		}
	}
}

func TestGitProvider_FollowsRedirectOnSameHost(t *testing.T) {
	wantCredentials := map[string]string{
		codebaseApi.GitProviderGithub:    "Bearer " + checkToken,
		codebaseApi.GitProviderGitlab:    checkToken,
		codebaseApi.GitProviderBitbucket: "Bearer " + checkToken,
	}

	for _, name := range redirectProviders {
		t.Run(name, func(t *testing.T) {
			var location, credential string

			transport := testutils.NewHTTPSTransport(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != movedPath {
					http.Redirect(w, r, location, http.StatusMovedPermanently)

					return
				}

				credential = r.Header.Get("Authorization") + r.Header.Get(gitLabTokenHeaderName)

				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, "null")
			})

			provider, apiURL := providerWithTransport(t, name, transport)
			location = "https://" + apiURL.Hostname() + movedPath

			_, err := provider.GetWebHooks(context.Background(), apiURL.String(), checkToken, "o/r")

			require.NoError(t, err)
			assert.Equal(t, wantCredentials[name], credential)
		})
	}
}

type apiWrite struct{ method, body string }

func newMovedAPI(t *testing.T, answer string, status int) (first, moved *[]apiWrite, transport *http.Transport) {
	t.Helper()

	first, moved = &[]apiWrite{}, &[]apiWrite{}

	transport = testutils.NewHTTPSTransport(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		request := apiWrite{method: r.Method, body: string(body)}

		w.Header().Set("Content-Type", "application/json")

		if r.URL.Path != movedPath {
			if r.Method == http.MethodGet {
				_, _ = io.WriteString(w, `{"id":5}`)

				return
			}

			*first = append(*first, request)

			http.Redirect(w, r, movedPath, status)

			return
		}

		*moved = append(*moved, request)

		switch r.Method {
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case http.MethodPost:
			w.WriteHeader(http.StatusCreated)

			_, _ = io.WriteString(w, answer)
		default:
			_, _ = io.WriteString(w, answer)
		}
	})

	return first, moved, transport
}

func TestGitProvider_WriteAfterRedirectOnSameHost(t *testing.T) {
	const defaultBranchOperation = "set default branch"

	operations := map[string]func(provider GitProvider, apiURL string) error{
		"create webhook": func(provider GitProvider, apiURL string) error {
			hook, err := provider.CreateWebHook(
				context.Background(), apiURL, checkToken, "o/r", "hook-secret", "https://hook.example.com", false,
			)
			if err == nil && !strings.Contains(hook.ID, "7") {
				return fmt.Errorf("webhook ID is %q", hook.ID)
			}

			return err
		},
		"delete webhook": func(provider GitProvider, apiURL string) error {
			return provider.DeleteWebHook(context.Background(), apiURL, checkToken, "o/r", "7")
		},
		"create project": func(provider GitProvider, apiURL string) error {
			return provider.CreateProject(context.Background(), apiURL, checkToken, "o/r", RepositorySettings{})
		},
		defaultBranchOperation: func(provider GitProvider, apiURL string) error {
			return provider.SetDefaultBranch(context.Background(), apiURL, checkToken, "o/r", "main")
		},
	}

	for _, name := range redirectProviders {
		for operationName, operation := range operations {
			if name == codebaseApi.GitProviderBitbucket && operationName == defaultBranchOperation {
				continue
			}

			for _, status := range []int{http.StatusFound, http.StatusTemporaryRedirect} {
				t.Run(fmt.Sprintf("%s/%s/%d", name, operationName, status), func(t *testing.T) {
					first, moved, transport := newMovedAPI(t, writeAnswers[name], status)
					provider, apiURL := providerWithTransport(t, name, transport)

					err := operation(provider, apiURL.String())

					if status == http.StatusTemporaryRedirect {
						require.NoError(t, err)
						assert.NotEmpty(t, *first)
						assert.Equal(t, *first, *moved)

						return
					}

					require.Len(t, *first, 1)
					assert.Empty(t, *moved)
					require.ErrorContains(t, err, fmt.Sprintf(
						"refused the redirect from https://%s: status %d changes the %s request to a GET",
						apiURL.Host, status, (*first)[0].method,
					))
					assert.NotContains(t, err.Error(), checkToken)
				})
			}
		}
	}
}
