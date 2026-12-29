package chain

import (
	"context"
	"errors"

	"github.com/go-logr/logr"
	"github.com/go-resty/resty/v2"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	gitproviderv2 "github.com/epam/edp-codebase-operator/v2/pkg/git"
	"github.com/epam/edp-codebase-operator/v2/pkg/gitaccess"
	"github.com/epam/edp-codebase-operator/v2/pkg/gitprovider"
	"github.com/epam/edp-codebase-operator/v2/pkg/util"
)

// DeleteWebHook is a chain element to delete webhook.
type DeleteWebHook struct {
	client      client.Client
	restyClient *resty.Client
	log         logr.Logger
}

// NewDeleteWebHook creates DeleteWebHook instance.
func NewDeleteWebHook(k8sClient client.Client, restyClient *resty.Client, log logr.Logger) *DeleteWebHook {
	return &DeleteWebHook{client: k8sClient, restyClient: restyClient, log: log}
}

// ServeRequest deletes webhook.
func (s *DeleteWebHook) ServeRequest(ctx context.Context, codebase *codebaseApi.Codebase) error {
	log := ctrl.LoggerFrom(ctx)

	if codebase.Spec.CiTool != util.CITekton {
		log.Info("Skip deleting webhook for non-Tekton CI tool")
		return nil
	}

	log.Info("Start deleting webhook...")

	if codebase.Status.GetWebHookRef() == "" {
		log.Info("Webhook ref is empty. Skip deleting webhook.")

		return nil
	}

	gitServer := &codebaseApi.GitServer{}
	if err := s.client.Get(
		ctx,
		client.ObjectKey{Name: codebase.Spec.GitServer, Namespace: codebase.Namespace},
		gitServer,
	); err != nil {
		log.Error(err, "Failed to delete webhook: unable to get GitServer", "gitServer", codebase.Spec.GitServer)

		return nil
	}

	apiURL, err := gitServer.GetAPIURL()
	if err != nil {
		log.Error(err, "Failed to delete webhook: unable to get the Git provider API URL")

		return nil
	}

	access := gitaccess.NewResolver(s.client, gitproviderv2.NewGitProviderFactory).Resolve(gitServer)

	gitProvider, creds, err := newAPIClient(ctx, gitServer, access, restyProvider(s.restyClient))
	if err != nil {
		log.Error(err, "Failed to delete webhook: unable to access the Git provider API")

		return nil
	}

	projectID := codebase.Spec.GetProjectID()

	err = gitProvider.DeleteWebHook(
		ctx,
		apiURL,
		creds.Token,
		projectID,
		codebase.Status.GetWebHookRef(),
	)
	if err != nil {
		if errors.Is(err, gitprovider.ErrWebHookNotFound) {
			log.Info("Webhook was not found. Skip deleting webhook")

			return nil
		}

		log.Error(err, "Failed to delete webhook")

		return nil
	}

	log.Info("Webhook has been deleted successfully")

	return nil
}
