package gitprovider

import (
	"context"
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

// providerWithTransport uses http.DefaultTransport for Bitbucket: the caller must not be a parallel test.
func providerWithTransport(t *testing.T, name string, transport *http.Transport) (GitProvider, *url.URL) {
	t.Helper()

	defaultTransport := http.DefaultTransport
	http.DefaultTransport = transport

	t.Cleanup(func() { http.DefaultTransport = defaultTransport })

	gitServer := gitServerFor(name)

	provider, err := NewProvider(gitServer, resty.New().SetTransport(transport), checkToken)
	require.NoError(t, err)

	apiURL, err := url.Parse(GetGitProviderAPIURL(gitServer))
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
			assert.Contains(t, credential, checkToken)
		})
	}
}
