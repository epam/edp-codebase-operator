package v2

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/http/httpproxy"
	ctrl "sigs.k8s.io/controller-runtime"

	"github.com/epam/edp-codebase-operator/v2/pkg/redirect"
	"github.com/epam/edp-codebase-operator/v2/pkg/util"
)

const (
	httpsPrefix = "https://"

	httpConnectTimeout = 30 * time.Second
	httpHeaderTimeout  = httpStallSeconds * time.Second
)

// git selects http.<url>.extraHeader with the first address of the operation and also sends it to the
// address of a redirect. With redirects off, git cannot find a repository that moved on the same host:
// url.<address>.insteadOf gives it the final address and keeps the URL of origin.
func (p *CLIGitProvider) redirectConfig(ctx context.Context, remoteURL, service string) ([]gitConfig, error) {
	if !strings.HasPrefix(remoteURL, httpsPrefix) {
		return nil, nil
	}

	userInfo, address := cutUserInfo(remoteURL)
	_, parseErr := url.Parse(address)

	var credential *url.Userinfo

	switch {
	// The SSH key wins over the token: see buildEnv.
	case p.config.Token != "" && p.config.SSHKey == "":
		credential = url.UserPassword(p.config.Username, p.config.Token)
	case userInfo != "":
		username, password, _ := strings.Cut(strings.TrimSuffix(userInfo, "@"), ":")
		credential = url.UserPassword(unescape(username), unescape(password))
	case parseErr == nil || util.URLUserInfo(remoteURL) == "":
		return nil, nil
	}

	noRedirects := gitConfig{"http.followRedirects", "false"}

	if parseErr != nil {
		return []gitConfig{noRedirects}, nil
	}

	final, err := finalURL(ctx, address, service, credential)
	if errors.Is(err, redirect.ErrRefused) {
		return nil, fmt.Errorf("failed to request %s: %w", address, err)
	}

	// Go refuses some certificates and proxies that git accepts: git connects and reports.
	if err != nil {
		ctrl.LoggerFrom(ctx).Info("Failed to check the repository for a redirect, git runs with redirects off",
			"repository", address, "error", p.redact(err.Error()))

		return []gitConfig{noRedirects}, nil
	}

	if final == address {
		return []gitConfig{noRedirects}, nil
	}

	final = httpsPrefix + userInfo + strings.TrimPrefix(final, httpsPrefix)

	return []gitConfig{noRedirects, {"url." + final + ".insteadOf", remoteURL}}, nil
}

// url.Parse cannot do this: git accepts characters in the user-info that net/url refuses.
func cutUserInfo(httpsURL string) (userInfo, address string) {
	rest := strings.TrimPrefix(httpsURL, httpsPrefix)

	authority := rest
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		authority = rest[:i]
	}

	userInfo = authority[:strings.LastIndex(authority, "@")+1]

	return userInfo, httpsPrefix + rest[len(userInfo):]
}

func unescape(s string) string {
	if decoded, err := url.PathUnescape(s); err == nil {
		return decoded
	}

	return s
}

// An error status is not an error here: git gets the same one and reports it.
func finalURL(ctx context.Context, address, service string, credential *url.Userinfo) (string, error) {
	separator := "?"
	if strings.Contains(address, "?") {
		separator = "&"
	}

	references := "/info/refs" + separator + "service=" + service

	req, err := http.NewRequestWithContext(
		ctx, http.MethodGet, strings.TrimSuffix(address, "/")+references, http.NoBody,
	)
	if err != nil {
		return "", err
	}

	password, _ := credential.Password()
	req.SetBasicAuth(credential.Username(), password)
	// A server or a proxy can select the answer by the name of the client.
	req.Header.Set("User-Agent", "git/2")
	// git-upload-pack answers version 2 without the list of references.
	req.Header.Set("Git-Protocol", "version=2")

	transport := newRemoteTransport()
	defer transport.CloseIdleConnections()

	resp, err := (&http.Client{Transport: &redirect.Guard{Base: transport}}).Do(req)
	if err != nil {
		// url.Error has the path of the redirect: the server can put a secret there.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}

		return "", err
	}

	_ = resp.Body.Close()

	if resp.Request.Response == nil {
		return address, nil
	}

	final, found := strings.CutSuffix(resp.Request.URL.String(), references)
	if !found {
		return "", fmt.Errorf(
			"%w from %s://%s: the new address is not a Git repository",
			redirect.ErrRefused, req.URL.Scheme, req.URL.Host,
		)
	}

	return final, nil
}

// The CA certificates and the proxy must be the ones that buildEnv gives to git.
func newRemoteTransport() *http.Transport {
	var roots *x509.CertPool

	if bundle := caBundle(); len(bundle) > 0 {
		roots = x509.NewCertPool()
		roots.AppendCertsFromPEM(bundle)
	}

	// http.ProxyFromEnvironment reads the environment only once.
	proxy := httpproxy.FromEnvironment().ProxyFunc()

	return &http.Transport{
		Proxy:                 func(req *http.Request) (*url.URL, error) { return proxy(req.URL) },
		DialContext:           (&net.Dialer{Timeout: httpConnectTimeout}).DialContext,
		TLSClientConfig:       &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout:   httpConnectTimeout,
		ResponseHeaderTimeout: httpHeaderTimeout,
	}
}
