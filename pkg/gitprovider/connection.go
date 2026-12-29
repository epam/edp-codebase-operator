package gitprovider

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
)

const (
	connectionCheckTimeout = 10 * time.Second
	maxCheckAnswerBytes    = 1 << 20
)

var errProxyRefused = errors.New("the HTTP proxy did not accept the connection")

type ConnectionCheck struct {
	Provider  string
	URL       string
	Authorize func(ctx context.Context, req *http.Request) error
	// IsAnswer tells an answer of the API from a login page that has a success status.
	IsAnswer func(body []byte) bool
}

// CheckConnection does not support Gerrit: use gerrit.CheckConnection.
func CheckConnection(
	ctx context.Context,
	gitServer *codebaseApi.GitServer,
	transport *http.Transport,
	token string,
) error {
	apiURL, err := gitServer.GetAPIURL()
	if err != nil {
		return err
	}

	var check ConnectionCheck

	switch gitServer.Spec.GitProvider {
	case codebaseApi.GitProviderGithub:
		check = ConnectionCheck{
			Provider: "GitHub",
			// An installation token has no user.
			URL:       apiURL + "/installation/repositories?per_page=1",
			Authorize: NewBearerTokenAuthProvider(token).Intercept,
			IsAnswer:  hasJSONField("repositories"),
		}
	case codebaseApi.GitProviderGitlab:
		check = ConnectionCheck{
			Provider: "GitLab",
			URL:      apiURL + "/api/v4/personal_access_tokens/self",
			Authorize: func(_ context.Context, req *http.Request) error {
				req.Header.Set(gitLabTokenHeaderName, token)

				return nil
			},
			IsAnswer: hasJSONField("id"),
		}
	case codebaseApi.GitProviderBitbucket:
		check = ConnectionCheck{
			Provider:  "Bitbucket",
			URL:       apiURL + "/user/workspaces",
			Authorize: NewBearerTokenAuthProvider(token).Intercept,
			IsAnswer:  hasJSONField("values"),
		}
	default:
		return fmt.Errorf("unsupported git provider %s", gitServer.Spec.GitProvider)
	}

	return check.Run(ctx, transport)
}

// Run sends the request one time and follows no redirect: a redirect can carry the credential to another host.
//
// The error goes to the GitServer status:
//   - It has no request header and no part of the answer.
//   - Its text is the same for the same failure: no source port and no timestamp.
func (c ConnectionCheck) Run(ctx context.Context, transport *http.Transport) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL, http.NoBody)
	if err != nil {
		return fmt.Errorf("the API URL of %s is not valid: check spec.url", c.Provider)
	}

	host := c.Provider + " host " + req.URL.Host

	if err := c.Authorize(ctx, req); err != nil {
		return fmt.Errorf("failed to set the credential for %s: %w", host, err)
	}

	checkTransport := transport.Clone()
	defer checkTransport.CloseIdleConnections()

	// Without this function the error of a refused CONNECT is only the reason phrase of the proxy.
	checkTransport.OnProxyConnectResponse = func(
		_ context.Context, _ *url.URL, _ *http.Request, resp *http.Response,
	) error {
		if resp.StatusCode != http.StatusOK {
			return errProxyRefused
		}

		return nil
	}

	checkClient := &http.Client{
		Transport: checkTransport,
		Timeout:   connectionCheckTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	resp, err := checkClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to connect to %s: %s", host, connectionCause(err))
	}

	defer func() { _ = resp.Body.Close() }()

	status := statusText(resp.StatusCode)

	switch {
	case resp.StatusCode == http.StatusOK:
	case isRateLimited(resp):
		return fmt.Errorf("%s rate limit reached: HTTP status %s", host, status)
	case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusForbidden:
		return fmt.Errorf("%s refused the credential: HTTP status %s", host, status)
	default:
		return fmt.Errorf("%s gave an unexpected answer: HTTP status %s", host, status)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxCheckAnswerBytes))
	if err != nil {
		return fmt.Errorf("failed to connect to %s: %s", host, connectionCause(err))
	}

	if !c.IsAnswer(body) {
		return fmt.Errorf("%s gave an answer that is not from the API: HTTP status %s", host, status)
	}

	return nil
}

// statusText does not use the reason phrase of the answer: it is text of the server.
func statusText(code int) string {
	return strings.TrimSpace(fmt.Sprintf("%d %s", code, http.StatusText(code)))
}

// isRateLimited separates a rate limit from a refused credential: GitHub can answer both with HTTP status 403.
func isRateLimited(resp *http.Response) bool {
	if resp.StatusCode == http.StatusTooManyRequests {
		return true
	}

	return resp.StatusCode == http.StatusForbidden &&
		(resp.Header.Get("X-RateLimit-Remaining") == "0" || resp.Header.Get("Retry-After") != "")
}

func hasJSONField(name string) func(body []byte) bool {
	return func(body []byte) bool {
		var fields map[string]json.RawMessage

		if err := json.Unmarshal(body, &fields); err != nil {
			return false
		}

		_, ok := fields[name]

		return ok
	}
}

// connectionCause returns no text of an error that can have a part of the answer.
func connectionCause(err error) string {
	var (
		unknownAuthority x509.UnknownAuthorityError
		wrongHost        x509.HostnameError
		invalidCert      x509.CertificateInvalidError
		dnsErr           *net.DNSError
		opErr            *net.OpError
		errno            syscall.Errno
		netErr           net.Error
	)

	switch {
	// Keep this case first: the error of a proxy that is down wraps a DNS, network or certificate error.
	case errors.Is(err, errProxyRefused), errors.As(err, &opErr) && opErr.Op == "proxyconnect":
		return errProxyRefused.Error()
	case errors.As(err, &unknownAuthority):
		return "x509: certificate signed by unknown authority: " +
			"set caCerts.enabled and caCerts.secret in the values of the codebase-operator chart"
	case errors.As(err, &wrongHost):
		return "x509: certificate is not valid for " + wrongHost.Host
	case errors.As(err, &invalidCert):
		if invalidCert.Reason == x509.Expired {
			return "x509: certificate has expired or is not yet valid"
		}

		return "x509: certificate is not valid"
	case errors.As(err, &dnsErr):
		if dnsErr.IsNotFound {
			return "no such host"
		}

		return "DNS lookup failed"
	case errors.As(err, &errno):
		return errno.Error()
	case errors.As(err, &netErr) && netErr.Timeout():
		return "timeout"
	case errors.As(err, &opErr) && opErr.Op == "remote error":
		// The error is a TLS alert: crypto/tls has a fixed text for each code.
		return "remote error: " + opErr.Err.Error()
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "the server closed the connection"
	case errors.Is(err, http.ErrSchemeMismatch):
		return http.ErrSchemeMismatch.Error()
	case strings.Contains(err.Error(), "invalid header field value"):
		return "the token has a character that an HTTP header does not permit, for example a line break"
	default:
		return "no valid HTTP answer"
	}
}
