package gitprovider

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metaV1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	"github.com/epam/edp-codebase-operator/v2/pkg/testutils"
)

const (
	checkToken = "s3cr3t-token"
	retryAfter = "3599"
)

func gitServerFor(provider string) *codebaseApi.GitServer {
	serverURL := "https://git.example.com"

	switch provider {
	case codebaseApi.GitProviderGithub:
		serverURL = "https://github.com"
	case codebaseApi.GitProviderBitbucket:
		serverURL = "https://bitbucket.org"
	}

	return &codebaseApi.GitServer{
		ObjectMeta: metaV1.ObjectMeta{Name: "git-server"},
		Spec:       codebaseApi.GitServerSpec{GitProvider: provider, URL: serverURL},
	}
}

func assertNoCredential(t *testing.T, err error) {
	t.Helper()

	for _, secret := range []string{checkToken, "<html>", retryAfter} {
		assert.NotContains(t, err.Error(), secret)
	}
}

func echoCredential(status int) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		credential := r.Header.Get("Authorization") + r.Header.Get("PRIVATE-TOKEN") + checkToken

		w.Header().Set("Location", "https://sso.example.com/?token="+credential)
		w.Header().Set("X-Request", credential)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `<html>`+credential+`</html>`)
	}
}

func withHeader(name, value string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(name, value)
		next(w, r)
	}
}

func TestCheckConnection_Answers(t *testing.T) {
	t.Parallel()

	tests := []struct {
		provider   string
		wantHost   string
		wantURI    string
		authHeader string
		wantAuth   string
		answer     string
		wantName   string
	}{
		{
			provider:   codebaseApi.GitProviderGithub,
			wantHost:   "api.github.com",
			wantURI:    "/installation/repositories?per_page=1",
			authHeader: "Authorization",
			wantAuth:   "Bearer " + checkToken,
			answer:     `{"total_count":1,"repositories":[{"id":1}]}`,
			wantName:   "GitHub host api.github.com",
		},
		{
			provider:   codebaseApi.GitProviderGitlab,
			wantHost:   "git.example.com",
			wantURI:    "/api/v4/personal_access_tokens/self",
			authHeader: "PRIVATE-TOKEN",
			wantAuth:   checkToken,
			answer:     `{"id":4,"active":true,"scopes":["api"]}`,
			wantName:   "GitLab host git.example.com",
		},
		{
			provider:   codebaseApi.GitProviderBitbucket,
			wantHost:   "api.bitbucket.org",
			wantURI:    "/2.0/user/workspaces",
			authHeader: "Authorization",
			wantAuth:   "Bearer " + checkToken,
			answer:     `{"pagelen":10,"values":[]}`,
			wantName:   "Bitbucket host api.bitbucket.org",
		},
	}

	answers := []struct {
		name      string
		write     http.HandlerFunc
		wantError string
	}{
		{
			name:      "refused credential",
			write:     echoCredential(http.StatusUnauthorized),
			wantError: " refused the credential: HTTP status 401 Unauthorized",
		},
		{
			name:      "used-up rate limit with 403",
			write:     withHeader("X-RateLimit-Remaining", "0", echoCredential(http.StatusForbidden)),
			wantError: " rate limit reached: HTTP status 403 Forbidden",
		},
		{
			name:      "429 without a rate limit header",
			write:     echoCredential(http.StatusTooManyRequests),
			wantError: " rate limit reached: HTTP status 429 Too Many Requests",
		},
		{
			name:      "retry time with 403",
			write:     withHeader("Retry-After", retryAfter, echoCredential(http.StatusForbidden)),
			wantError: " rate limit reached: HTTP status 403 Forbidden",
		},
		{
			name:      "credential without permission and a rate limit that is not used up",
			write:     withHeader("X-RateLimit-Remaining", "4999", echoCredential(http.StatusForbidden)),
			wantError: " refused the credential: HTTP status 403 Forbidden",
		},
		{
			name:      "refused credential and a used-up rate limit",
			write:     withHeader("X-RateLimit-Remaining", "0", echoCredential(http.StatusUnauthorized)),
			wantError: " refused the credential: HTTP status 401 Unauthorized",
		},
		{
			name:      "redirect to a login page",
			write:     echoCredential(http.StatusFound),
			wantError: " gave an unexpected answer: HTTP status 302 Found",
		},
		{
			name:      "login page with a success status",
			write:     echoCredential(http.StatusOK),
			wantError: " gave an answer that is not from the API: HTTP status 200 OK",
		},
	}

	for _, tt := range tests {
		check := func(t *testing.T, answer http.HandlerFunc) error {
			t.Helper()

			calls := 0
			transport := testutils.NewHTTPSTransport(t, func(w http.ResponseWriter, r *http.Request) {
				calls++

				assert.Equal(t, http.MethodGet, r.Method)
				assert.Equal(t, tt.wantHost, r.Host)
				assert.Equal(t, tt.wantURI, r.RequestURI)
				assert.Equal(t, tt.wantAuth, r.Header.Get(tt.authHeader))
				answer(w, r)
			})

			err := CheckConnection(context.Background(), gitServerFor(tt.provider), transport, checkToken)

			assert.Equal(t, 1, calls)

			return err
		}

		t.Run(tt.provider+": correct credential", func(t *testing.T) {
			t.Parallel()

			require.NoError(t, check(t, func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, tt.answer)
			}))
		})

		for _, answer := range answers {
			t.Run(tt.provider+": "+answer.name, func(t *testing.T) {
				t.Parallel()

				err := check(t, answer.write)
				require.EqualError(t, err, tt.wantName+answer.wantError)
				assertNoCredential(t, err)
			})
		}
	}
}

func TestCheckConnection_NoRequest(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		provider  string
		url       string
		wantError string
	}{
		{
			name:      "host with a space",
			provider:  codebaseApi.GitProviderGitlab,
			url:       "https://git example.com",
			wantError: "GitServer git-server: spec.url must be https://host or https://host:port",
		},
		{
			name:      "provider without a check",
			provider:  codebaseApi.GitProviderGerrit,
			url:       "https://git.example.com",
			wantError: "unsupported git provider gerrit",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			transport := testutils.NewHTTPSTransport(t, func(http.ResponseWriter, *http.Request) {
				t.Error("the credential is sent")
			})

			gitServer := gitServerFor(tt.provider)
			gitServer.Spec.URL = tt.url

			require.ErrorContains(t,
				CheckConnection(context.Background(), gitServer, transport, checkToken), tt.wantError)
		})
	}
}

func TestConnectionCheck_Run_RefusedAPIURL(t *testing.T) {
	t.Parallel()

	check := ConnectionCheck{Provider: "GitLab", URL: "https://bot:s3cret@git example.com"}

	require.EqualError(t, check.Run(context.Background(), &http.Transport{}),
		"the API URL of GitLab is not valid: check spec.url")
}

func refuseConnections(transport *http.Transport) {
	transport.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, err
		}

		_ = listener.Close()

		return (&net.Dialer{}).DialContext(ctx, "tcp", listener.Addr().String())
	}
}

func TestCheckConnection_ConnectionFailure(t *testing.T) {
	t.Parallel()

	hijack := func(serve func(conn *tls.Conn, r *http.Request)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				return
			}

			serve(conn.(*tls.Conn), r)

			_ = conn.Close()
		}
	}
	dialError := func(err error) func(*http.Transport) {
		return func(transport *http.Transport) {
			transport.DialContext = func(context.Context, string, string) (net.Conn, error) {
				return nil, err
			}
		}
	}

	useProxy := func(transport *http.Transport) {
		transport.Proxy = http.ProxyURL(&url.URL{
			Scheme: "http", Host: "proxy.example.com:3128", User: url.UserPassword("bot", checkToken),
		})
	}

	tests := []struct {
		name      string
		handler   http.HandlerFunc
		token     string
		transport func(transport *http.Transport)
		wantCause string
	}{
		{
			name:      "connection refused",
			transport: refuseConnections,
			wantCause: "connection refused",
		},
		{
			name: "unknown host",
			transport: dialError(&net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{
				Err: "no such host", Name: "git.example.com", Server: "10.96.0.10:53", IsNotFound: true,
			}}),
			wantCause: "no such host",
		},
		{
			name: "DNS server does not answer",
			transport: dialError(&net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{
				Err: "read udp 10.244.0.5:41234->10.96.0.10:53: i/o timeout", Name: "git.example.com", IsTimeout: true,
			}}),
			wantCause: "DNS lookup failed",
		},
		{
			name: "no answer in time",
			handler: func(_ http.ResponseWriter, r *http.Request) {
				<-r.Context().Done()
			},
			transport: func(transport *http.Transport) {
				transport.ResponseHeaderTimeout = 50 * time.Millisecond
			},
			wantCause: "timeout",
		},
		{
			name: "connection reset",
			handler: hijack(func(conn *tls.Conn, _ *http.Request) {
				tcpConn := conn.NetConn().(*net.TCPConn)
				_ = tcpConn.SetLinger(0)
				_ = tcpConn.Close()
			}),
			wantCause: "connection reset by peer",
		},
		{
			name:      "connection closed without an answer",
			handler:   hijack(func(*tls.Conn, *http.Request) {}),
			wantCause: "the server closed the connection",
		},
		{
			name: "connection closed in the middle of the answer",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Length", "1000")
				_, _ = io.WriteString(w, `{"id":4`)
			},
			wantCause: "the server closed the connection",
		},
		{
			name: "TLS version that the server refuses",
			transport: func(transport *http.Transport) {
				transport.TLSClientConfig.MinVersion = tls.VersionTLS10
				transport.TLSClientConfig.MaxVersion = tls.VersionTLS11
			},
			wantCause: "remote error: tls: protocol version not supported",
		},
		{
			name: "HTTP server on the HTTPS port",
			transport: func(transport *http.Transport) {
				srv := httptest.NewServer(http.NotFoundHandler())
				t.Cleanup(srv.Close)

				transport.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
					return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
				}
			},
			wantCause: "http: server gave HTTP response to HTTPS client",
		},
		{
			name: "answer is not HTTP",
			handler: hijack(func(conn *tls.Conn, r *http.Request) {
				_, _ = io.WriteString(conn, "220 "+r.Header.Get("PRIVATE-TOKEN")+"\r\n\r\n")
			}),
			wantCause: "no valid HTTP answer",
		},
		{
			name: "certificate of an unknown authority",
			transport: func(transport *http.Transport) {
				transport.TLSClientConfig.RootCAs = x509.NewCertPool()
			},
			wantCause: "x509: certificate signed by unknown authority: " +
				"set caCerts.enabled and caCerts.secret in the values of the codebase-operator chart",
		},
		{
			name: "expired certificate",
			transport: func(transport *http.Transport) {
				transport.TLSClientConfig.Time = func() time.Time {
					return time.Date(2200, time.January, 1, 0, 0, 0, 0, time.UTC)
				}
			},
			wantCause: "x509: certificate has expired or is not yet valid",
		},
		{
			name: "certificate of another host",
			transport: func(transport *http.Transport) {
				transport.TLSClientConfig.ServerName = "git.example.org"
			},
			wantCause: "x509: certificate is not valid for git.example.org",
		},
		{
			name: "HTTP proxy is down",
			transport: func(transport *http.Transport) {
				useProxy(transport)
				refuseConnections(transport)
			},
			wantCause: "the HTTP proxy did not accept the connection",
		},
		{
			name: "unknown host of the HTTP proxy",
			transport: func(transport *http.Transport) {
				useProxy(transport)
				dialError(&net.DNSError{Err: "no such host", Name: "proxy.example.com", IsNotFound: true})(transport)
			},
			wantCause: "the HTTP proxy did not accept the connection",
		},
		{
			name: "HTTP proxy denies the host",
			transport: func(transport *http.Transport) {
				proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					conn, _, err := w.(http.Hijacker).Hijack()
					if err != nil {
						return
					}

					_, _ = io.WriteString(conn, "HTTP/1.1 403 "+r.Header.Get("Proxy-Authorization")+"\r\n\r\n")
					_ = conn.Close()
				}))
				t.Cleanup(proxy.Close)

				useProxy(transport)

				transport.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
					return (&net.Dialer{}).DialContext(ctx, "tcp", proxy.Listener.Addr().String())
				}
			},
			wantCause: "the HTTP proxy did not accept the connection",
		},
		{
			name:      "token with a line break",
			token:     checkToken + "\n",
			wantCause: "the token has a character that an HTTP header does not permit, for example a line break",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler := tt.handler
			if handler == nil {
				handler = func(w http.ResponseWriter, _ *http.Request) {
					_, _ = io.WriteString(w, `{"id":4}`)
				}
			}

			transport := testutils.NewHTTPSTransport(t, handler)
			if tt.transport != nil {
				tt.transport(transport)
			}

			token := tt.token
			if token == "" {
				token = checkToken
			}

			err := CheckConnection(context.Background(), gitServerFor(codebaseApi.GitProviderGitlab), transport, token)
			require.EqualError(t, err, "failed to connect to GitLab host git.example.com: "+tt.wantCause)
			assertNoCredential(t, err)
		})
	}
}
