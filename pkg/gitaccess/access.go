// Package gitaccess resolves a GitServer to its secret name, mode, repository URL,
// Git client and credentials.
package gitaccess

import (
	"context"
	"fmt"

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
// The field in use selects the mode: secretRef is HTTPS, nameSshKeySecret is SSH.
// The keys of the GitServer secret never select the mode.
func (r *Resolver) Resolve(gitServer *codebaseApi.GitServer) *Access {
	secretName, mode := gitServer.GetSecretNameAndMode()

	access := &Access{
		client:     r.client,
		newGit:     r.newGit,
		namespace:  gitServer.Namespace,
		secretName: secretName,
		mode:       mode,
	}

	if mode == codebaseApi.GitServerModeHTTPS {
		access.transport = httpsTransport{gitServer: gitServer}
	} else {
		access.transport = sshTransport{gitServer: gitServer}
	}

	return access
}

type Access struct {
	client     client.Reader
	newGit     gitproviderv2.GitProviderFactory
	namespace  string
	secretName string
	mode       codebaseApi.GitServerMode
	transport  transport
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

func (a *Access) readSecret(ctx context.Context) (*corev1.Secret, error) {
	secret := &corev1.Secret{}
	if err := a.client.Get(ctx, client.ObjectKey{Namespace: a.namespace, Name: a.secretName}, secret); err != nil {
		return nil, fmt.Errorf("failed to get GitServer secret %s: %w", a.secretName, err)
	}

	return secret, nil
}
