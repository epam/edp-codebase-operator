// Package gitaccess resolves a GitServer to its secret name, repository URL, Git client and credentials.
package gitaccess

import (
	"context"
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	gitproviderv2 "github.com/epam/edp-codebase-operator/v2/pkg/git"
	"github.com/epam/edp-codebase-operator/v2/pkg/util"
)

type Resolver struct {
	client client.Reader
	newGit gitproviderv2.GitProviderFactory
}

func NewResolver(c client.Reader, newGit gitproviderv2.GitProviderFactory) *Resolver {
	return &Resolver{client: c, newGit: newGit}
}

// Resolve reads nothing from the cluster.
// With a GitServer that Check refuses, each operation that reads the GitServer secret fails with the error of Check.
func (r *Resolver) Resolve(gitServer *codebaseApi.GitServer) *Access {
	access := &Access{
		client:    r.client,
		newGit:    r.newGit,
		gitServer: gitServer,
		err:       Check(gitServer),
	}

	if access.err == nil {
		access.secretName = gitServer.Spec.SecretRef.Name
	}

	return access
}

func Check(gitServer *codebaseApi.GitServer) error {
	if err := CheckGitHost(gitServer); err != nil {
		return err
	}

	_, err := gitServer.GetSecretName()

	return err
}

// The error does not hold spec.gitHost: it can hold credentials.
func CheckGitHost(gitServer *codebaseApi.GitServer) error {
	gitHost := gitServer.Spec.GitHost

	if strings.ContainsAny(gitHost, "/@") {
		return fmt.Errorf(
			"GitServer %s: spec.gitHost must be a host name, without a scheme, a path or credentials",
			gitServer.Name,
		)
	}

	if gitServer.Spec.GitProvider == codebaseApi.GitProviderBitbucket &&
		!strings.EqualFold(gitHost, util.BitbucketCloudHost) {
		return fmt.Errorf("GitServer %s: spec.gitHost must be %s for Bitbucket", gitServer.Name, util.BitbucketCloudHost)
	}

	return nil
}

type Access struct {
	client     client.Reader
	newGit     gitproviderv2.GitProviderFactory
	gitServer  *codebaseApi.GitServer
	secretName string
	err        error
}

type Credentials struct {
	Token         string
	WebhookSecret string
}

// HTTPS is the address of a Git server and the credentials for Basic authentication.
type HTTPS struct {
	// URL has no path and no trailing slash.
	URL      string
	Username string
	Token    string
}

func (a *Access) SecretName() string {
	return a.secretName
}

// The leading slash of gitURLPath is optional.
func (a *Access) RepositoryURL(gitURLPath string) string {
	return a.gitServer.GetHTTPSRepositoryURL(gitURLPath)
}

// Each operation of the client reads the GitServer secret before it runs.
func (a *Access) Git() gitproviderv2.Git {
	return &git{access: a}
}

// See BatchPusher.Push for the batch order, the result and the error modes. Each push and retry reads
// the GitServer secret.
func (a *Access) PushRepository(
	ctx context.Context,
	directory, defaultBranch string,
) (remoteAhead bool, err error) {
	return gitproviderv2.NewBatchPusher(a.Git(), maxPushBytes(a.gitServer.Spec.GitProvider)).
		Push(ctx, directory, defaultBranch)
}

// Call Credentials before each API operation. Use the result within 60 seconds.
func (a *Access) Credentials(ctx context.Context) (Credentials, error) {
	secret, err := a.readSecret(ctx)
	if err != nil {
		return Credentials{}, err
	}

	return Credentials{
		Token:         string(secret.Data[util.GitServerSecretTokenField]),
		WebhookSecret: string(secret.Data[util.GitServerSecretWebhookSecretField]),
	}, nil
}

// HTTPS fails when the GitServer secret has no username or token.
// Call it before each API operation. Use the result within 60 seconds.
func (a *Access) HTTPS(ctx context.Context) (HTTPS, error) {
	cfg, err := a.gitConfig(ctx)
	if err != nil {
		return HTTPS{}, err
	}

	return HTTPS{URL: a.gitServer.GetHTTPSURL(), Username: cfg.Username, Token: cfg.Token}, nil
}

func (a *Access) CheckSecret(ctx context.Context) error {
	_, err := a.readSecret(
		ctx,
		util.GitServerSecretTokenField,
		util.GitServerSecretUserNameField,
		util.GitServerSecretWebhookSecretField,
	)

	return err
}

func (a *Access) gitConfig(ctx context.Context) (gitproviderv2.Config, error) {
	secret, err := a.readSecret(ctx, util.GitServerSecretTokenField, util.GitServerSecretUserNameField)
	if err != nil {
		return gitproviderv2.Config{}, err
	}

	return gitproviderv2.Config{
		Token:    string(secret.Data[util.GitServerSecretTokenField]),
		Username: string(secret.Data[util.GitServerSecretUserNameField]),
	}, nil
}

func (a *Access) readSecret(ctx context.Context, requiredKeys ...string) (*corev1.Secret, error) {
	if a.err != nil {
		return nil, a.err
	}

	secret := &corev1.Secret{}
	if err := a.client.Get(
		ctx,
		client.ObjectKey{Namespace: a.gitServer.Namespace, Name: a.secretName},
		secret,
	); err != nil {
		return nil, fmt.Errorf("failed to get GitServer secret %s: %w", a.secretName, err)
	}

	var missing []string

	for _, key := range requiredKeys {
		if len(secret.Data[key]) == 0 {
			missing = append(missing, key)
		}
	}

	if len(missing) > 0 {
		return nil, fmt.Errorf(
			"GitServer secret %s has no value for required keys: %s",
			a.secretName,
			strings.Join(missing, ", "),
		)
	}

	return secret, nil
}
