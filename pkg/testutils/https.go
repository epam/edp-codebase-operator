package testutils

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

// NewHTTPSTransport starts a local HTTPS server. The transport sends the requests for each host to it.
func NewHTTPSTransport(t *testing.T, handler http.HandlerFunc) *http.Transport {
	t.Helper()

	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)

	transport := srv.Client().Transport.(*http.Transport).Clone()
	transport.TLSClientConfig.ServerName = "example.com"
	transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}

	return transport
}
