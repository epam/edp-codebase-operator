package v1

import (
	"fmt"
	"strings"

	metaV1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	GitProviderGerrit    = "gerrit"
	GitProviderGithub    = "github"
	GitProviderGitlab    = "gitlab"
	GitProviderBitbucket = "bitbucket"
)

const defaultHTTPSPort = 443

type GitServerMode string

const (
	GitServerModeHTTPS GitServerMode = "https"
	GitServerModeSSH   GitServerMode = "ssh"
)

// GitServerSecretRef references a Secret in the namespace of the GitServer.
type GitServerSecretRef struct {
	// Name of the Secret.
	// +kubebuilder:validation:MinLength=1
	// +required
	Name string `json:"name"`
}

// GitServerSpec defines the desired state of GitServer.
// +kubebuilder:validation:XValidation:rule="has(self.secretRef) != has(self.nameSshKeySecret)",message="exactly one of secretRef and nameSshKeySecret must be set"
// +kubebuilder:validation:XValidation:rule="!has(self.secretRef) || !has(self.gitProvider) || self.gitProvider != 'gerrit'",message="secretRef is not supported with gitProvider gerrit: use nameSshKeySecret"
type GitServerSpec struct {
	GitHost string `json:"gitHost"`

	// GitUser is a user name for git server.
	// Not used with secretRef.
	// +kubebuilder:default:=git
	// +optional
	GitUser string `json:"gitUser"`

	HttpsPort int32 `json:"httpsPort"`

	// SshPort is the SSH port of the git server.
	// Not used with secretRef.
	// Default with nameSshKeySecret for gitlab and bitbucket: 22.
	// +optional
	SshPort int32 `json:"sshPort,omitempty"`

	// SecretRef references the GitServer secret in the namespace of the GitServer.
	// Git operations use HTTPS only; the id_rsa key is ignored.
	// Not supported with gitProvider gerrit: use nameSshKeySecret.
	// Exactly one of secretRef and nameSshKeySecret must be set.
	// Required keys:
	//   - token: Git provider access token, used as the HTTPS Git password and the API token
	//   - username: Git user for HTTPS
	//   - secretString: Webhook secret for validating webhook requests
	// +optional
	SecretRef *GitServerSecretRef `json:"secretRef,omitempty"`

	// NameSshKeySecret is the name of the Kubernetes secret containing Git repository credentials.
	// Git operations use SSH only, with the user from gitUser.
	// Not supported with gitProvider github: use secretRef.
	// Exactly one of secretRef and nameSshKeySecret must be set.
	// Required keys:
	//   - token: Git provider access token, used as the API token
	//   - id_rsa: SSH private key for Git operations
	//   - secretString: Webhook secret for validating webhook requests
	// For Gerrit provider, only id_rsa key is required and used.
	// The operator verifies the server's host key against its ssh-known-hosts ConfigMap;
	// hosts other than github.com, gitlab.com, bitbucket.org and ssh.bitbucket.org must be added there first.
	// +kubebuilder:example:=my-git-credentials
	// +kubebuilder:validation:MinLength=1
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
// +kubebuilder:printcolumn:name="Host",type="string",JSONPath=".spec.gitHost",description="GitSever host"
// +kubebuilder:printcolumn:name="Git Provider",type="string",JSONPath=".spec.gitProvider",description="Git Provider type"

// GitServer is the Schema for the gitservers API.
type GitServer struct {
	metaV1.TypeMeta   `json:",inline"`
	metaV1.ObjectMeta `json:"metadata,omitempty"`

	Spec   GitServerSpec   `json:"spec,omitempty"`
	Status GitServerStatus `json:"status,omitempty"`
}

// The API server guarantees that exactly one of secretRef and nameSshKeySecret is set.
func (in *GitServer) GetSecretNameAndMode() (name string, mode GitServerMode) {
	if in.Spec.SecretRef != nil {
		return in.Spec.SecretRef.Name, GitServerModeHTTPS
	}

	return in.Spec.NameSshKeySecret, GitServerModeSSH
}

// The leading slash of gitURLPath is optional. Port 443 and an unset port are omitted.
func (in *GitServer) GetHTTPSRepositoryURL(gitURLPath string) string {
	host := in.Spec.GitHost

	if in.Spec.HttpsPort != 0 && in.Spec.HttpsPort != defaultHTTPSPort {
		host = fmt.Sprintf("%s:%d", host, in.Spec.HttpsPort)
	}

	return fmt.Sprintf("https://%s/%s.git", host, strings.TrimPrefix(gitURLPath, "/"))
}

// +kubebuilder:object:root=true

// GitServerList contains a list of GitServer.
type GitServerList struct {
	metaV1.TypeMeta `json:",inline"`
	metaV1.ListMeta `json:"metadata,omitempty"`
	Items           []GitServer `json:"items"`
}

func init() {
	SchemeBuilder.Register(&GitServer{}, &GitServerList{})
}
