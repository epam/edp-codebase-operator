package util

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	corev1 "k8s.io/api/core/v1"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
)

const (
	logCodebaseNameKey = "codebase_name"
	CrSuffixGit        = ".git"
)

var (
	protocolRegexp = regexp.MustCompile(`^(https://)|^(http://)`)
)

func TrimGitFromURL(url string) string {
	for strings.HasSuffix(url, CrSuffixGit) {
		url = strings.TrimSuffix(url, CrSuffixGit)
	}

	return url
}

func AddGitToURL(url string) string {
	if !strings.HasSuffix(url, CrSuffixGit) {
		url += CrSuffixGit
	}

	return url
}

func GetRepoUrlForClone(c *codebaseApi.Codebase) (string, error) {
	log.Info("Setup repo url", "codebase_name", c.Name)

	if c.Spec.Strategy == codebaseApi.Clone {
		log.Info("strategy is clone. Try to use default value...", logCodebaseNameKey, c.Name)
		return tryGetRepoUrl(&c.Spec)
	}

	log.Info("TriggerType is not clone. Start build url...", logCodebaseNameKey, c.Name)

	u := BuildTemplateRepoUrl(&c.Spec)

	log.Info("Repository url has been generated", "url", u, logCodebaseNameKey, c.Name)

	return u, nil
}

func tryGetRepoUrl(spec *codebaseApi.CodebaseSpec) (string, error) {
	if spec.Repository == nil {
		return "", errors.New("repository cannot be nil for specified strategy")
	}

	return spec.Repository.Url, nil
}

func BuildTemplateRepoUrl(spec *codebaseApi.CodebaseSpec) string {
	log.Info("Start building repo url", "base url", GithubDomain, "spec", spec)

	repo := strings.ToLower(fmt.Sprintf("tmpl-%v-%v-%v", spec.Lang, spec.BuildTool, spec.Framework))

	return fmt.Sprintf("%v/%v.git", GithubDomain, repo)
}

// GetHostWithProtocol adds protocol to host if it is not presented.
func GetHostWithProtocol(host string) string {
	if protocolRegexp.MatchString(host) {
		return host
	}

	return fmt.Sprintf("https://%v", host)
}

// SSHHost returns the host for SSH connections to a git server.
// Bitbucket Cloud SSH endpoint: ssh.bitbucket.org. HTTPS and web links stay on gitHost.
func SSHHost(gitProvider, gitHost string) string {
	if gitProvider == codebaseApi.GitProviderBitbucket && strings.EqualFold(gitHost, BitbucketCloudHost) {
		return BitbucketCloudSSHHost
	}

	return gitHost
}

// GetSSHUrl returns ssh url for git server.
func GetSSHUrl(gitServer *codebaseApi.GitServer, repoName string) string {
	host := SSHHost(gitServer.Spec.GitProvider, gitServer.Spec.GitHost)

	if gitServer.Spec.GitProvider == codebaseApi.GitProviderGerrit {
		return fmt.Sprintf("ssh://%s:%d/%s", host, gitServer.Spec.SshPort, repoName)
	}

	return fmt.Sprintf("git@%s:%s.git", host, repoName)
}

// GetHTTPSUrl returns https url for git server and codebase.
func GetHTTPSUrl(gitServer *codebaseApi.GitServer, repoName string) string {
	return fmt.Sprintf("https://%s/%s.git", gitServer.Spec.GitHost, repoName)
}

// GetProjectGitUrl returns git url for project based on available authentication method.
func GetProjectGitUrl(
	gitServer *codebaseApi.GitServer,
	gitServerSecret *corev1.Secret,
	repoName string,
) string {
	if len(gitServerSecret.Data[PrivateSShKeyName]) == 0 {
		return GetHTTPSUrl(gitServer, repoName)
	}

	return GetSSHUrl(gitServer, repoName)
}
