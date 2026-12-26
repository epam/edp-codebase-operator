package v2

import (
	"net/http"

	"github.com/go-git/go-git/v5/plumbing/transport/client"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"

	"github.com/epam/edp-codebase-operator/v2/pkg/redirect"
)

// go-git takes the HTTP client of a remote operation only from its global protocol map.
func init() {
	client.InstallProtocol("https", githttp.NewClient(&http.Client{Transport: &redirect.Guard{}}))
}
