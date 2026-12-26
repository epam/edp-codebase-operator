// Package gitaccess resolves a GitServer to its secret name, mode, repository URL,
// Git client and credentials.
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
// The keys of the GitServer secret never select the mode.
func (r *Resolver) Resolve(gitServer *codebaseApi.GitServer) *Access {
	secretName, mode := gitServer.GetSecretNameAndMode()

	access := &Access{
		client:        r.client,
		newGit:        r.newGit,
		namespace:     gitServer.Namespace,
		gitServerName: gitServer.Name,
		provider:      gitServer.Spec.GitProvider,
		gitHostErr:    CheckGitHost(gitServer),
		secretName:    secretName,
		mode:          mode,
	}

	if mode == codebaseApi.GitServerModeHTTPS {
		access.transport = httpsTransport{gitServer: gitServer}
	} else {
		access.transport = sshTransport{gitServer: gitServer}
	}

	return access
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
	client        client.Reader
	newGit        gitproviderv2.GitProviderFactory
	namespace     string
	gitServerName string
	provider      string
	gitHostErr    error
	secretName    string
	mode          codebaseApi.GitServerMode
	transport     transport
}

type Credentials struct {
	Token         string
	WebhookSecret string

	// SSH is the zero value on a GitServer with secretRef.
	SSH SSH
}

type SSH struct {
	Host string
	Port int32
	User string
	Key  string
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

func (a *Access) Mode() codebaseApi.GitServerMode {
	return a.mode
}

// The leading slash of gitURLPath is optional.
func (a *Access) RepositoryURL(gitURLPath string) string {
	return a.transport.repositoryURL(gitURLPath)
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
	return gitproviderv2.NewBatchPusher(a.Git(), maxPushBytes(a.provider)).Push(ctx, directory, defaultBranch)
}

// Call Credentials before each API or SSH operation. Use the result within 60 seconds.
func (a *Access) Credentials(ctx context.Context) (Credentials, error) {
	secret, err := a.readSecret(ctx)
	if err != nil {
		return Credentials{}, err
	}

	return Credentials{
		Token:         string(secret.Data[util.GitServerSecretTokenField]),
		WebhookSecret: string(secret.Data[util.GitServerSecretWebhookSecretField]),
		SSH:           a.transport.ssh(secret),
	}, nil
}

// HTTPS fails on a GitServer without secretRef and when the GitServer secret has no username or token.
// Call it before each API operation. Use the result within 60 seconds.
func (a *Access) HTTPS(ctx context.Context) (HTTPS, error) {
	https, ok := a.transport.(httpsTransport)
	if !ok {
		return HTTPS{}, fmt.Errorf("GitServer %s has no secretRef: HTTPS needs it", a.gitServerName)
	}

	secret, err := a.readGitSecret(ctx)
	if err != nil {
		return HTTPS{}, err
	}

	cfg := https.gitConfig(secret)

	return HTTPS{URL: https.gitServer.GetHTTPSURL(), Username: cfg.Username, Token: cfg.Token}, nil
}

func (a *Access) readGitSecret(ctx context.Context) (*corev1.Secret, error) {
	secret, err := a.readSecret(ctx)
	if err != nil {
		return nil, err
	}

	if err := a.checkKeys(secret, a.transport.requiredGitKeys()); err != nil {
		return nil, err
	}

	return secret, nil
}

func (a *Access) CheckSecret(ctx context.Context) error {
	secret, err := a.readSecret(ctx)
	if err != nil {
		return err
	}

	return a.checkKeys(secret, a.transport.requiredKeys())
}

func (a *Access) checkKeys(secret *corev1.Secret, keys []string) error {
	var missing []string

	for _, key := range keys {
		if len(secret.Data[key]) == 0 {
			missing = append(missing, key)
		}
	}

	if len(missing) > 0 {
		return fmt.Errorf(
			"GitServer secret %s has no value for required keys: %s",
			a.secretName,
			strings.Join(missing, ", "),
		)
	}

	return nil
}

func (a *Access) readSecret(ctx context.Context) (*corev1.Secret, error) {
	if a.gitHostErr != nil {
		return nil, a.gitHostErr
	}

	if a.secretName == "" {
		return nil, fmt.Errorf("GitServer %s has no secretRef", a.gitServerName)
	}

	secret := &corev1.Secret{}
	if err := a.client.Get(ctx, client.ObjectKey{Namespace: a.namespace, Name: a.secretName}, secret); err != nil {
		return nil, fmt.Errorf("failed to get GitServer secret %s: %w", a.secretName, err)
	}

	return secret, nil
}
