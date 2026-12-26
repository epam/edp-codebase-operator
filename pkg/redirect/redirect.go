// Package redirect keeps a credential from plain HTTP and from other hosts after an HTTP redirect.
package redirect

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Guard permits a redirect only to HTTPS on the same host and port, and removes the user-info from its address.
//
// http.Client.CheckRedirect cannot do this: net/http and go-git put the address of the redirect,
// with its user-info, into their errors.
type Guard struct {
	// Base nil is http.DefaultTransport. Set TLS and proxy options here: resty and go-git set them
	// only on an *http.Transport.
	Base http.RoundTripper
}

func (g *Guard) RoundTrip(req *http.Request) (*http.Response, error) {
	base := g.Base
	if base == nil {
		base = http.DefaultTransport
	}

	resp, err := base.RoundTrip(req)
	if err != nil {
		return nil, err
	}

	if err := check(req.URL, resp); err != nil {
		if resp.Body != nil {
			_ = resp.Body.Close()
		}

		return nil, err
	}

	return resp, nil
}

// check gives an error without the path and the query of the new address: the server can put a secret there.
func check(from *url.URL, resp *http.Response) error {
	switch resp.StatusCode {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
	default:
		return nil
	}

	location := resp.Header.Get("Location")
	if location == "" {
		return nil
	}

	to, err := from.Parse(location)
	if err != nil {
		return fmt.Errorf("refused the redirect from %s://%s to an address that is not valid", from.Scheme, from.Host)
	}

	if to.Scheme != "https" || !sameHostPort(from, to) {
		return fmt.Errorf(
			"refused the redirect from %s://%s to %s://%s: the token goes only to HTTPS on the same host and port",
			from.Scheme, from.Host, to.Scheme, to.Host,
		)
	}

	if to.User != nil {
		to.User = nil
		resp.Header.Set("Location", to.String())
	}

	return nil
}

func sameHostPort(a, b *url.URL) bool {
	return strings.EqualFold(a.Hostname(), b.Hostname()) && port(a) == port(b)
}

func port(u *url.URL) string {
	if u.Port() == "" && u.Scheme == "https" {
		return "443"
	}

	return u.Port()
}
