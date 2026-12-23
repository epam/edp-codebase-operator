package gitaccess

import (
	"context"

	gitproviderv2 "github.com/epam/edp-codebase-operator/v2/pkg/git"
)

var _ gitproviderv2.Git = (*git)(nil)

// Each operation reads the GitServer secret and runs on a new client built from it.
type git struct {
	access *Access
}

func (g *git) fresh(ctx context.Context) (gitproviderv2.Git, error) {
	secret, err := g.access.readSecret(ctx)
	if err != nil {
		return nil, err
	}

	if err := g.access.checkKeys(secret, g.access.transport.requiredGitKeys()); err != nil {
		return nil, err
	}

	return g.access.newGit(g.access.transport.gitConfig(secret)), nil
}

func (g *git) Clone(ctx context.Context, repoURL, destination string) error {
	c, err := g.fresh(ctx)
	if err != nil {
		return err
	}

	return c.Clone(ctx, repoURL, destination)
}

func (g *git) Commit(ctx context.Context, directory, message string, ops ...gitproviderv2.CommitOps) error {
	c, err := g.fresh(ctx)
	if err != nil {
		return err
	}

	return c.Commit(ctx, directory, message, ops...)
}

func (g *git) Push(ctx context.Context, directory string, refspecs ...string) error {
	c, err := g.fresh(ctx)
	if err != nil {
		return err
	}

	return c.Push(ctx, directory, refspecs...)
}

func (g *git) Checkout(ctx context.Context, directory, branchName string, remote bool) error {
	c, err := g.fresh(ctx)
	if err != nil {
		return err
	}

	return c.Checkout(ctx, directory, branchName, remote)
}

func (g *git) GetCurrentBranchName(ctx context.Context, directory string) (string, error) {
	c, err := g.fresh(ctx)
	if err != nil {
		return "", err
	}

	return c.GetCurrentBranchName(ctx, directory)
}

func (g *git) CheckPermissions(ctx context.Context, repoURL string) error {
	c, err := g.fresh(ctx)
	if err != nil {
		return err
	}

	return c.CheckPermissions(ctx, repoURL)
}

func (g *git) ListRemoteBranches(ctx context.Context, repoURL string) ([]string, error) {
	c, err := g.fresh(ctx)
	if err != nil {
		return nil, err
	}

	return c.ListRemoteBranches(ctx, repoURL)
}

func (g *git) ResolveRemoteReference(ctx context.Context, repoURL, ref string) (string, error) {
	c, err := g.fresh(ctx)
	if err != nil {
		return "", err
	}

	return c.ResolveRemoteReference(ctx, repoURL, ref)
}

func (g *git) ListRemoteReferences(ctx context.Context, repoURL string) (map[string]string, error) {
	c, err := g.fresh(ctx)
	if err != nil {
		return nil, err
	}

	return c.ListRemoteReferences(ctx, repoURL)
}

func (g *git) FetchObjects(ctx context.Context, directory string, refs ...string) error {
	c, err := g.fresh(ctx)
	if err != nil {
		return err
	}

	return c.FetchObjects(ctx, directory, refs...)
}

func (g *git) CreateRemoteBranchViaRefUpdate(ctx context.Context, repoURL, branchName, fromRef string) error {
	c, err := g.fresh(ctx)
	if err != nil {
		return err
	}

	return c.CreateRemoteBranchViaRefUpdate(ctx, repoURL, branchName, fromRef)
}

func (g *git) RemoveBranch(ctx context.Context, directory, branchName string) error {
	c, err := g.fresh(ctx)
	if err != nil {
		return err
	}

	return c.RemoveBranch(ctx, directory, branchName)
}

func (g *git) CreateChildBranch(ctx context.Context, directory, parentBranch, newBranch string) error {
	c, err := g.fresh(ctx)
	if err != nil {
		return err
	}

	return c.CreateChildBranch(ctx, directory, parentBranch, newBranch)
}

func (g *git) Init(ctx context.Context, directory string) error {
	c, err := g.fresh(ctx)
	if err != nil {
		return err
	}

	return c.Init(ctx, directory)
}

func (g *git) AddRemoteLink(ctx context.Context, directory, remoteURL string) error {
	c, err := g.fresh(ctx)
	if err != nil {
		return err
	}

	return c.AddRemoteLink(ctx, directory, remoteURL)
}

func (g *git) CheckoutRemoteBranch(ctx context.Context, directory, branchName string) error {
	c, err := g.fresh(ctx)
	if err != nil {
		return err
	}

	return c.CheckoutRemoteBranch(ctx, directory, branchName)
}
