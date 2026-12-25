package util

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
)

const (
	logCodebaseNameKey = "codebase_name"
	CrSuffixGit        = ".git"
)

var (
	protocolRegexp = regexp.MustCompile(`^(https://)|^(http://)`)
)

// URLUserInfo takes all up to the last "@": git accepts, and prints, a password with an unencoded "/" or space.
func URLUserInfo(rawURL string) string {
	_, rest, found := strings.Cut(rawURL, "://")
	if !found {
		return ""
	}

	return rest[:strings.LastIndex(rest, "@")+1]
}

func RedactURL(rawURL string) string {
	return strings.Replace(rawURL, URLUserInfo(rawURL), "", 1)
}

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

func CloneSourceURL(c *codebaseApi.Codebase) string {
	if c.Spec.Repository == nil {
		return ""
	}

	return c.Spec.Repository.Url
}

// The error does not hold the URL: it can hold credentials.
func CheckCloneSourceURL(c *codebaseApi.Codebase) error {
	if c.Spec.Strategy != codebaseApi.Clone || protocolRegexp.MatchString(CloneSourceURL(c)) {
		return nil
	}

	return errors.New("spec.repository.url must start with http:// or https://")
}

func BuildTemplateRepoUrl(spec *codebaseApi.CodebaseSpec) string {
	log.Info("Start building repo url", "base url", GithubDomain)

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
