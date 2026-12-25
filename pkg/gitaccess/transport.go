package gitaccess

import (
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	gitproviderv2 "github.com/epam/edp-codebase-operator/v2/pkg/git"
	"github.com/epam/edp-codebase-operator/v2/pkg/util"
)

const defaultSSHPort = 22

type transport interface {
	repositoryURL(gitURLPath string) string
	gitConfig(secret *corev1.Secret) gitproviderv2.Config
	ssh(secret *corev1.Secret) SSH
	requiredKeys() []string
	requiredGitKeys() []string
}

// Git user: the secret username. The id_rsa key and the SSH fields of the GitServer are not read.
type httpsTransport struct {
	gitServer *codebaseApi.GitServer
}

func (m httpsTransport) repositoryURL(gitURLPath string) string {
	return m.gitServer.GetHTTPSRepositoryURL(gitURLPath)
}

func (m httpsTransport) gitConfig(secret *corev1.Secret) gitproviderv2.Config {
	return gitproviderv2.Config{
		Token:    string(secret.Data[util.GitServerSecretTokenField]),
		Username: string(secret.Data[util.GitServerSecretUserNameField]),
	}
}

func (httpsTransport) ssh(*corev1.Secret) SSH {
	return SSH{}
}

func (m httpsTransport) requiredKeys() []string {
	return append(m.requiredGitKeys(), util.GitServerSecretWebhookSecretField)
}

func (httpsTransport) requiredGitKeys() []string {
	return []string{util.GitServerSecretTokenField, util.GitServerSecretUserNameField}
}

// Git user: spec.gitUser. The secret username and token are not used for Git.
type sshTransport struct {
	gitServer *codebaseApi.GitServer
}

// The scp form carries no port: Git operations of GitLab and Bitbucket use 22, not spec.sshPort.
func (m sshTransport) repositoryURL(gitURLPath string) string {
	path := strings.TrimPrefix(gitURLPath, "/")

	if m.gitServer.Spec.GitProvider == codebaseApi.GitProviderGerrit {
		return fmt.Sprintf("ssh://%s:%d/%s", m.host(), m.port(), path)
	}

	return fmt.Sprintf("git@%s:%s.git", m.host(), path)
}

func (m sshTransport) gitConfig(secret *corev1.Secret) gitproviderv2.Config {
	return gitproviderv2.Config{
		SSHKey:  string(secret.Data[util.PrivateSShKeyName]),
		SSHUser: m.gitServer.Spec.GitUser,
	}
}

func (m sshTransport) ssh(secret *corev1.Secret) SSH {
	return SSH{
		Host: m.host(),
		Port: m.port(),
		User: m.gitServer.Spec.GitUser,
		Key:  string(secret.Data[util.PrivateSShKeyName]),
	}
}

// The secret of a legacy Gerrit GitServer is outside the GitServer secret format.
func (m sshTransport) requiredKeys() []string {
	if m.gitServer.Spec.GitProvider == codebaseApi.GitProviderGerrit {
		return nil
	}

	return []string{
		util.GitServerSecretTokenField,
		util.GitServerSecretWebhookSecretField,
		util.PrivateSShKeyName,
	}
}

func (sshTransport) requiredGitKeys() []string {
	return nil
}

func (m sshTransport) host() string {
	return util.SSHHost(m.gitServer.Spec.GitProvider, m.gitServer.Spec.GitHost)
}

// port returns spec.sshPort. Default for GitLab and Bitbucket: 22. Gerrit has no default.
func (m sshTransport) port() int32 {
	port := m.gitServer.Spec.SshPort
	if port != 0 {
		return port
	}

	switch m.gitServer.Spec.GitProvider {
	case codebaseApi.GitProviderGitlab, codebaseApi.GitProviderBitbucket:
		return defaultSSHPort
	default:
		return port
	}
}
