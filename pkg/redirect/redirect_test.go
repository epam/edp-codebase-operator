package redirect

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/epam/edp-codebase-operator/v2/pkg/testutils"
)

func TestGuard(t *testing.T) {
	t.Parallel()

	const (
		refusedPrefix = "refused the redirect from https://git.example.com to "
		rule          = ": the token goes only to HTTPS on the same host and port"
	)

	tests := map[string]struct {
		location  string
		wantHost  string
		wantError string
	}{
		"relative address": {
			location: "/moved",
			wantHost: "git.example.com",
		},
		"default port and user-info": {
			location: "https://usr:s3cret@GIT.example.com:443/moved",
			wantHost: "GIT.example.com:443",
		},
		"another HTTPS host": {
			location:  "https://usr:s3cret@other.example.com/moved?sig=s3cret",
			wantError: refusedPrefix + "https://other.example.com" + rule,
		},
		"another port": {
			location:  "https://git.example.com:8443/moved",
			wantError: refusedPrefix + "https://git.example.com:8443" + rule,
		},
		"HTTP on the default port": {
			location:  "http://usr:s3cret@git.example.com/moved?sig=s3cret",
			wantError: refusedPrefix + "http://git.example.com" + rule,
		},
		"HTTP on the same port": {
			location:  "http://git.example.com:443/moved",
			wantError: refusedPrefix + "http://git.example.com:443" + rule,
		},
		"address that is not valid": {
			location:  "https://usr:s3cret@git.example.com:port/moved",
			wantError: refusedPrefix + "an address that is not valid",
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			guard := &Guard{
				Base: testutils.NewHTTPSTransport(t, func(w http.ResponseWriter, r *http.Request) {
					if !strings.HasPrefix(r.URL.Path, "/moved") {
						w.Header().Set("Location", tt.location)
						w.WriteHeader(http.StatusPermanentRedirect)
					}
				}),
			}

			resp, err := (&http.Client{Transport: guard}).Get("https://git.example.com/o/app")

			if tt.wantError != "" {
				require.Error(t, err)
				assert.Equal(t, `Get "https://git.example.com/o/app": `+tt.wantError, err.Error())

				return
			}

			require.NoError(t, err)
			require.NoError(t, resp.Body.Close())
			assert.Equal(t, tt.wantHost, resp.Request.URL.Host)
			assert.Nil(t, resp.Request.URL.User)
		})
	}
}

func TestGuard_RedirectWithoutAddress(t *testing.T) {
	t.Parallel()

	guard := &Guard{Base: testutils.NewHTTPSTransport(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusFound)
	})}

	resp, err := (&http.Client{Transport: guard}).Get("https://git.example.com")

	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	assert.Equal(t, http.StatusFound, resp.StatusCode)
}
