package chain

import (
	"context"
	"fmt"

	ctrl "sigs.k8s.io/controller-runtime"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	gitproviderv2 "github.com/epam/edp-codebase-operator/v2/pkg/git"
)

// origin holds the credentials of the current origin remote. Clone strategy: the cloned repository
// before the push, the GitServer after it.
func CheckoutBranch(
	ctx context.Context,
	branchName string,
	repoContext *GitRepositoryContext,
	cb *codebaseApi.Codebase,
	origin gitproviderv2.Git,
) error {
	log := ctrl.LoggerFrom(ctx)
	gitProvider := repoContext.Access.Git()

	currentBranchName, err := gitProvider.GetCurrentBranchName(ctx, repoContext.WorkDir)
	if err != nil {
		return fmt.Errorf("failed to get current branch name: %w", err)
	}

	if currentBranchName == branchName {
		log.Info("Default branch is already active", "name", branchName)
		return nil
	}

	switch cb.Spec.Strategy {
	case "create":
		if err := gitProvider.Checkout(ctx, repoContext.WorkDir, branchName, false); err != nil {
			return fmt.Errorf("failed to checkout to default branch %s (create strategy): %w", branchName, err)
		}

	case "clone":
		if err := origin.Checkout(ctx, repoContext.WorkDir, branchName, true); err != nil {
			return fmt.Errorf("failed to checkout to default branch %s (clone strategy): %w", branchName, err)
		}
	case "import":
		if err := gitProvider.CheckoutRemoteBranch(ctx, repoContext.WorkDir, branchName); err != nil {
			return fmt.Errorf("failed to checkout to default branch %s (import strategy): %w", branchName, err)
		}
	default:
		return fmt.Errorf("failed to checkout, unsupported strategy: '%s'", cb.Spec.Strategy)
	}

	return nil
}
