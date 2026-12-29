package chain

import (
	"context"
	"fmt"
	"strconv"

	metaV1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	gitproviderv2 "github.com/epam/edp-codebase-operator/v2/pkg/git"
	"github.com/epam/edp-codebase-operator/v2/pkg/gitaccess"
	"github.com/epam/edp-codebase-operator/v2/pkg/util"
)

type GitRepositoryContext struct {
	GitServer  *codebaseApi.GitServer
	Access     *gitaccess.Access
	RepoGitUrl string
	WorkDir    string
}

func setIntermediateSuccessFields(
	ctx context.Context,
	c client.Client,
	cb *codebaseApi.Codebase,
	action codebaseApi.ActionType,
) error {
	// Set WebHookRef from WebHookID for backward compatibility.
	webHookRef := cb.Status.WebHookRef
	if webHookRef == "" && cb.Status.WebHookID != 0 {
		webHookRef = strconv.Itoa(cb.Status.WebHookID)
	}

	cb.Status = codebaseApi.CodebaseStatus{
		Status:          util.StatusInProgress,
		Available:       false,
		LastTimeUpdated: metaV1.Now(),
		Action:          action,
		Result:          codebaseApi.Success,
		Username:        "system",
		Value:           "inactive",
		FailureCount:    cb.Status.FailureCount,
		Git:             cb.Status.Git,
		WebHookID:       cb.Status.WebHookID,
		WebHookRef:      webHookRef,
		GitWebUrl:       cb.Status.GitWebUrl,
	}

	if err := c.Status().Update(ctx, cb); err != nil {
		return fmt.Errorf("failed to update status field of %q resource 'Codebase': %w", cb.Name, err)
	}

	return nil
}

// updateGitStatusWithPatch updates the codebase Git status using Patch instead of Update.
// If a conflict occurs, the function returns an error, causing the reconciliation
// to requeue automatically via the controller-runtime framework.
func updateGitStatusWithPatch(
	ctx context.Context,
	c client.Client,
	codebase *codebaseApi.Codebase,
	action codebaseApi.ActionType,
	gitStatus string,
) error {
	// Skip update if status already matches (idempotency check)
	if codebase.Status.Git == gitStatus {
		return nil
	}

	// Create patch based on current object state
	patch := client.MergeFrom(codebase.DeepCopy())

	// Modify the status field
	codebase.Status.Git = gitStatus

	// Apply patch to status subresource
	if err := c.Status().Patch(ctx, codebase, patch); err != nil {
		setFailedFields(codebase, action, err.Error())

		return fmt.Errorf("failed to patch git status to %s for codebase %s: %w",
			gitStatus, codebase.Name, err)
	}

	return nil
}

// PrepareGitRepository leaves provider-specific steps, such as Gerrit hooks, to the caller.
func PrepareGitRepository(
	ctx context.Context,
	c client.Client,
	codebase *codebaseApi.Codebase,
	gitProviderFactory gitproviderv2.GitProviderFactory,
) (*GitRepositoryContext, error) {
	log := ctrl.LoggerFrom(ctx)

	gitRepoCtx, err := GetGitRepositoryContext(ctx, c, codebase, gitProviderFactory)
	if err != nil {
		return nil, err
	}

	gitProvider := gitRepoCtx.Access.Git()

	if !util.DoesDirectoryExist(gitRepoCtx.WorkDir) || util.IsDirectoryEmpty(gitRepoCtx.WorkDir) {
		log.Info("Start cloning repository", "url", gitRepoCtx.RepoGitUrl)

		if err := gitProvider.Clone(ctx, gitRepoCtx.RepoGitUrl, gitRepoCtx.WorkDir); err != nil {
			return nil, fmt.Errorf("failed to clone git repository: %w", err)
		}

		log.Info("Repository has been cloned", "url", gitRepoCtx.RepoGitUrl)
	}

	log.Info("Start checkout default branch", "branch", codebase.Spec.DefaultBranch)

	err = CheckoutBranch(ctx, codebase.Spec.DefaultBranch, gitRepoCtx, codebase, gitProvider)
	if err != nil {
		return nil, fmt.Errorf("failed to checkout default branch %v: %w", codebase.Spec.DefaultBranch, err)
	}

	log.Info("Default branch has been checked out", "branch", codebase.Spec.DefaultBranch)

	return gitRepoCtx, nil
}

func GetGitRepositoryContext(
	ctx context.Context,
	c client.Client,
	codebase *codebaseApi.Codebase,
	gitProviderFactory gitproviderv2.GitProviderFactory,
) (*GitRepositoryContext, error) {
	gitServer := &codebaseApi.GitServer{}
	if err := c.Get(
		ctx,
		client.ObjectKey{Name: codebase.Spec.GitServer, Namespace: codebase.Namespace},
		gitServer,
	); err != nil {
		return nil, fmt.Errorf("failed to get GitServer: %w", err)
	}

	if err := gitaccess.Check(gitServer); err != nil {
		return nil, err
	}

	access := gitaccess.NewResolver(c, gitProviderFactory).Resolve(gitServer)

	repoURL, err := access.RepositoryURL(codebase.Spec.GetProjectID())
	if err != nil {
		return nil, err
	}

	return &GitRepositoryContext{
		GitServer:  gitServer,
		Access:     access,
		RepoGitUrl: repoURL,
		WorkDir:    util.GetWorkDir(codebase.Name, codebase.Namespace),
	}, nil
}
