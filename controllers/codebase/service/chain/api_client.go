package chain

import (
	"context"
	"fmt"

	"github.com/go-resty/resty/v2"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	"github.com/epam/edp-codebase-operator/v2/pkg/gitaccess"
	"github.com/epam/edp-codebase-operator/v2/pkg/gitprovider"
	"github.com/epam/edp-codebase-operator/v2/pkg/util"
)

// Call newAPIClient before each API operation: a token is used within 60 seconds of its read.
// An empty token fails.
func newAPIClient[T any](
	ctx context.Context,
	gitServer *codebaseApi.GitServer,
	access *gitaccess.Access,
	build func(gitServer *codebaseApi.GitServer, token string) (T, error),
) (T, gitaccess.Credentials, error) {
	var none T

	creds, err := access.Credentials(ctx)
	if err != nil {
		return none, gitaccess.Credentials{}, err
	}

	if creds.Token == "" {
		return none, gitaccess.Credentials{}, missingSecretKey(access, util.GitServerSecretTokenField)
	}

	apiClient, err := build(gitServer, creds.Token)
	if err != nil {
		return none, gitaccess.Credentials{}, fmt.Errorf("failed to create git provider: %w", err)
	}

	return apiClient, creds, nil
}

func restyProvider(
	restyClient *resty.Client,
) func(gitServer *codebaseApi.GitServer, token string) (gitprovider.GitProvider, error) {
	return func(gitServer *codebaseApi.GitServer, token string) (gitprovider.GitProvider, error) {
		return gitprovider.NewProvider(gitServer, restyClient, token)
	}
}

func missingSecretKey(access *gitaccess.Access, key string) error {
	return fmt.Errorf("GitServer secret %s has no value for required keys: %s", access.SecretName(), key)
}
