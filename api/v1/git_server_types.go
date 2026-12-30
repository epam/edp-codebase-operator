package v1

import (
	"fmt"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	metaV1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
)

const (
	GitProviderGerrit    = "gerrit"
	GitProviderGithub    = "github"
	GitProviderGitlab    = "gitlab"
	GitProviderBitbucket = "bitbucket"
)

const (
	httpsScheme       = "https://"
	bitbucketCloudURL = "https://bitbucket.org"
	gitHubCloudHost   = "github.com"
)

// GitServerSecretRef references a Secret in the namespace of the GitServer.
type GitServerSecretRef struct {
	// Name of the Secret.
	// +kubebuilder:validation:MinLength=1
	// +required
	Name string `json:"name"`
}

// GitServerSpec defines the desired state of GitServer.
// +kubebuilder:validation:XValidation:rule="!has(self.url) || !has(self.gitProvider) || self.gitProvider != 'bitbucket' || self.url == 'https://bitbucket.org'",message="must be https://bitbucket.org for Bitbucket",fieldPath=".url"
type GitServerSpec struct {
	// URL is the address of the Git server: https://host or https://host:port.
	// The host is a DNS name in lower case with at least one letter, an IPv4 address or an IPv6 address in brackets.
	// The port is from 1 to 65535 and not 443.
	// No credentials, path, final slash, query or fragment.
	// With gitProvider bitbucket it is https://bitbucket.org.
	// A GitServer needs url: without it, its status has an error that gives the correction.
	// +kubebuilder:validation:MaxLength=512
	// +kubebuilder:validation:XValidation:rule="self.matches('^https://([^:[]+|[[][^]]*:[^]]*[]])(:[1-9][0-9]{0,4})?$') && (self.startsWith('https://[') ? isIP(self.substring(9, self.indexOf(']'))) : isIP(self.substring(8).split(':')[0]) || (!format.dns1123Subdomain().validate(self.substring(8).split(':')[0]).hasValue() && self.substring(8).matches('[a-z]'))) && (url(self).getPort() == '' || int(url(self).getPort()) <= 65535) && !self.endsWith(':443')",message="must be https://host or https://host:port, with a host that is a DNS name in lower case with at least one letter, an IPv4 address or an IPv6 address in brackets, a port from 1 to 65535 that is not 443, and no credentials, path, final slash, query or fragment"
	// +kubebuilder:example:=`https://git.example.com:8443`
	// +optional
	URL string `json:"url,omitempty"`

	// GitHost is not used, removed in 3.19. Use url.
	// +optional
	GitHost string `json:"gitHost,omitempty"`

	// GitUser is not used, removed in 3.19.
	// +optional
	GitUser string `json:"gitUser,omitempty"`

	// HttpsPort is not used, removed in 3.19. Use url.
	// +optional
	HttpsPort int32 `json:"httpsPort,omitempty"`

	// SshPort is not used, removed in 3.19.
	// +optional
	SshPort int32 `json:"sshPort,omitempty"`

	// SecretRef references the GitServer secret in the namespace of the GitServer.
	// Git operations use HTTPS only.
	// A GitServer needs secretRef: without it, its status has an error that gives the correction.
	// Required keys:
	//   - token: Git provider access token, used as the HTTPS Git password and the API token.
	//     GitHub: a GitHub App installation token. Gerrit: the HTTP credential of the user. Bitbucket: the raw API token.
	//   - username: Git user for HTTPS
	//   - secretString: Webhook secret for validating webhook requests
	// +optional
	SecretRef *GitServerSecretRef `json:"secretRef,omitempty"`

	// NameSshKeySecret is not used, removed in 3.19. Use secretRef.
	// +optional
	NameSshKeySecret string `json:"nameSshKeySecret,omitempty"`

	// GitProvider is a git provider type. It can be gerrit, gitlab, github or bitbucket. Default value is github.
	// +kubebuilder:validation:Enum=gerrit;gitlab;github;bitbucket
	// +kubebuilder:default:=github
	// +optional
	GitProvider string `json:"gitProvider,omitempty"`

	// SkipWebhookSSLVerification is a flag to skip webhook tls verification.
	// +optional
	SkipWebhookSSLVerification bool `json:"skipWebhookSSLVerification"`

	// WebhookUrl is a URL for webhook that will be created in the git provider.
	// If not set, a new EventListener and Ingress will be created and used for webhooks.
	// +optional
	// +kubebuilder:example:=`https://webhook-url.com`
	WebhookUrl string `json:"webhookUrl,omitempty"`

	// TektonDisabled disables creation of Tekton EventListener and associated
	// Ingress/Route resources for this GitServer.
	// Use this when the git provider's native CI (e.g. GitLab CI, GitHub Actions)
	// is used instead of Tekton, or when webhook endpoints are managed externally.
	// +optional
	TektonDisabled bool `json:"tektonDisabled,omitempty"`
}

// GitServerStatus defines the observed state of GitServer.
type GitServerStatus struct {
	// Error represents error message if something went wrong.
	// +optional
	Error string `json:"error,omitempty"`

	// Connected shows if operator is connected to git server.
	// +optional
	Connected bool `json:"connected"`

	// Status indicates the current status of the GitServer.
	// Possible values are: ok, failed.
	// +optional
	Status string `json:"status,omitempty"`
}

func (in *GitServerStatus) SetFailed(err string) {
	in.Error = err
	in.Status = "failed"
}

func (in *GitServerStatus) SetSuccess() {
	in.Error = ""
	in.Status = "ok"
}

func (in *GitServerStatus) IsSuccess() bool {
	return in.Status == "ok"
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=gs
// +kubebuilder:storageversion
// +kubebuilder:printcolumn:name="Connected",type="boolean",JSONPath=".status.connected",description="Is connected to git server"
// +kubebuilder:printcolumn:name="URL",type="string",JSONPath=".spec.url",description="URL of the Git server"
// +kubebuilder:printcolumn:name="Git Provider",type="string",JSONPath=".spec.gitProvider",description="Git Provider type"

// GitServer is the Schema for the gitservers API.
type GitServer struct {
	metaV1.TypeMeta   `json:",inline"`
	metaV1.ObjectMeta `json:"metadata,omitempty"`

	Spec   GitServerSpec   `json:"spec,omitempty"`
	Status GitServerStatus `json:"status,omitempty"`
}

// The error does not hold spec.url: it can hold credentials.
func (in *GitServer) CheckURL() error {
	_, err := in.parseURL()

	return err
}

// Keep the check equal to the CEL rules of GitServerSpec.
// In a rule, do not scan or join the result of a url() function: kube-apiserver before 1.38 refuses the CRD
// because of the cost budget.
func (in *GitServer) parseURL() (*url.URL, error) {
	if in.Spec.GitProvider == GitProviderBitbucket && in.Spec.URL != bitbucketCloudURL {
		return nil, fmt.Errorf("GitServer %s: spec.url must be %s for Bitbucket", in.Name, bitbucketCloudURL)
	}

	if in.Spec.URL == "" {
		return nil, fmt.Errorf(
			"GitServer %s has no url: set spec.url, for example https://git.example.com or https://git.example.com:8443",
			in.Name,
		)
	}

	u, err := url.Parse(in.Spec.URL)
	if err != nil || in.Spec.URL != httpsScheme+u.Host || !isURLHost(u.Hostname()) || !isURLPort(u) {
		return nil, fmt.Errorf(
			"GitServer %s: spec.url must be https://host or https://host:port, "+
				"with a host that is a DNS name in lower case with at least one letter, an IPv4 address or an IPv6 address in brackets, "+
				"a port from 1 to 65535 that is not 443, and no credentials, path, final slash, query or fragment",
			in.Name,
		)
	}

	return u, nil
}

// isURLHost makes the same calls as the CEL functions isIP and format.dns1123Subdomain.
func isURLHost(host string) bool {
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.Zone() == "" && !addr.Is4In6()
	}

	// DNS-1123 also permits a name without a letter, for example 192.0.2.01.
	return len(validation.IsDNS1123Subdomain(host)) == 0 && strings.ContainsFunc(host, unicode.IsLetter)
}

func isURLPort(u *url.URL) bool {
	port := u.Port()
	if port == "" {
		return !strings.HasSuffix(u.Host, ":")
	}

	_, err := strconv.ParseUint(port, 10, 16)

	return err == nil && port[0] != '0' && port != "443"
}

func (in *GitServer) GetSecretName() (string, error) {
	if in.Spec.SecretRef == nil || in.Spec.SecretRef.Name == "" {
		return "", fmt.Errorf("GitServer %s has no secretRef: set spec.secretRef.name", in.Name)
	}

	return in.Spec.SecretRef.Name, nil
}

func (in *GitServer) GetHTTPSURL() (string, error) {
	if err := in.CheckURL(); err != nil {
		return "", err
	}

	return in.Spec.URL, nil
}

func (in *GitServer) GetHTTPSRepositoryURL(gitURLPath string) (string, error) {
	serverURL, err := in.GetHTTPSURL()
	if err != nil {
		return "", err
	}

	return fmt.Sprintf("%s/%s.git", serverURL, strings.TrimPrefix(gitURLPath, "/")), nil
}

// For GitLab and Gerrit the caller adds the API path.
func (in *GitServer) GetAPIURL() (string, error) {
	u, err := in.parseURL()
	if err != nil {
		return "", err
	}

	switch in.Spec.GitProvider {
	case GitProviderBitbucket:
		return "https://api.bitbucket.org/2.0", nil
	case GitProviderGithub:
		// https://docs.github.com/en/get-started/learning-about-github/about-versions-of-github-docs#github-enterprise-server
		if u.Hostname() == gitHubCloudHost {
			return "https://api.github.com", nil
		}

		return in.Spec.URL + "/api/v3", nil
	default:
		return in.Spec.URL, nil
	}
}

// +kubebuilder:object:root=true

// GitServerList contains a list of GitServer.
type GitServerList struct {
	metaV1.TypeMeta `json:",inline"`
	metaV1.ListMeta `json:"metadata,omitempty"`
	Items           []GitServer `json:"items"`
}

func init() {
	SchemeBuilder.Register(addKnownTypes(&GitServer{}, &GitServerList{}))
}
