package gitserver

import (
	"fmt"

	"k8s.io/apimachinery/pkg/util/validation"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	"github.com/epam/edp-codebase-operator/v2/pkg/gitaccess"
	"github.com/epam/edp-codebase-operator/v2/pkg/util"
)

const upgradeGuideURL = "https://docs.kuberocketci.io/docs/operator-guide/upgrade/upgrade-krci-3.18"

func secretRefError(gitServer *codebaseApi.GitServer, access *gitaccess.Access) error {
	if access.Mode() == codebaseApi.GitServerModeHTTPS {
		return nil
	}

	secretName := access.SecretName()
	cause := "GitServer has no secretRef"
	secretRule := "The secret must have"
	tokenRule := ""

	switch gitServer.Spec.GitProvider {
	case codebaseApi.GitProviderGithub:
		cause += ": GitHub requires a GitHub App"
		secretRule = "The secret must come from a GitHub App and have"
	case codebaseApi.GitProviderGerrit:
		cause += ": HTTPS is required for Gerrit"
	default:
		if secretName != "" {
			return nil
		}

		if gitServer.Spec.GitProvider == codebaseApi.GitProviderBitbucket {
			tokenRule = fmt.Sprintf(" The key %s must have the raw API token.", util.GitServerSecretTokenField)
		}
	}

	action := "Set spec.secretRef.name to the name of the GitServer secret."

	// The CRD accepts any string in nameSshKeySecret. Only a Secret name is safe in a shell command.
	if len(validation.IsDNS1123Subdomain(secretName)) == 0 {
		action = fmt.Sprintf(
			"Run:\n"+`kubectl patch gitserver %s -n %s --type merge -p '{"spec":{"secretRef":{"name":"%s"}}}'`,
			gitServer.Name, gitServer.Namespace, secretName,
		)
	}

	return fmt.Errorf(
		"%s. %s\n%s the keys %s, %s and %s.%s See %s",
		cause, action, secretRule,
		util.GitServerSecretTokenField,
		util.GitServerSecretUserNameField,
		util.GitServerSecretWebhookSecretField,
		tokenRule,
		upgradeGuideURL,
	)
}
