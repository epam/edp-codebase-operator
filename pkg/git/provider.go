package v2

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/http"
	"github.com/go-git/go-git/v5/storage/memory"
	ctrl "sigs.k8s.io/controller-runtime"

	"github.com/epam/edp-codebase-operator/v2/pkg/util"
)

const (
	defaultCommitName  = "codebase"
	defaultCommitEmail = "codebase@krci.local"

	// RefSpecPushAllBranches is the refspec for pushing all branches.
	// Equivalent to git push --all
	RefSpecPushAllBranches = "refs/heads/*:refs/heads/*"

	// RefSpecPushAllTags is the refspec for pushing all tags.
	// Equivalent to git push --tags
	RefSpecPushAllTags = "refs/tags/*:refs/tags/*"

	// refSpecFetchBranches and refSpecFetchTags are the only namespaces fetched.
	// refs/pull, refs/merge-requests and refs/changes are excluded.
	refSpecFetchBranches = "+refs/heads/*:refs/heads/*"
	refSpecFetchTags     = "+refs/tags/*:refs/tags/*"
)

// commitOps holds options for commit operations.
type commitOps struct {
	allowEmptyCommit bool
}

// CommitOps is a function that applies options to commitOps.
type CommitOps func(*commitOps)

// CommitAllowEmpty returns an option to allow empty commits.
func CommitAllowEmpty() CommitOps {
	return func(o *commitOps) {
		o.allowEmptyCommit = true
	}
}

// Config is the credential of a remote. Without a token, remote operations are anonymous.
type Config struct {
	Token    string
	Username string
}

// GitProvider runs the go-git operations: local ref operations, init, remote link, packless remote operations.
type GitProvider struct {
	config Config
}

// NewGitProvider creates a new GitProvider with the given configuration.
func NewGitProvider(cfg Config) *GitProvider {
	return &GitProvider{
		config: cfg,
	}
}

// Call checkRemoteURL before each remote operation: go-git has a transport for other protocols.
// The error does not hold the URL: it can hold credentials.
func checkRemoteURL(remoteURL string) error {
	for protocol := range strings.SplitSeq(allowedProtocols, ":") {
		if strings.HasPrefix(remoteURL, protocol+"://") {
			return nil
		}
	}

	return errors.New("the remote URL must start with https://")
}

func (p *GitProvider) getAuth() transport.AuthMethod {
	if p.config.Token == "" {
		return nil
	}

	return &http.BasicAuth{
		Username: p.config.Username,
		Password: p.config.Token,
	}
}

// GetCurrentBranchName returns the name of the current branch.
func (p *GitProvider) GetCurrentBranchName(ctx context.Context, directory string) (string, error) {
	log := ctrl.LoggerFrom(ctx).WithValues("directory", directory)
	log.Info("Getting current branch")

	repo, err := git.PlainOpen(directory)
	if err != nil {
		return "", fmt.Errorf("failed to open repository at %q: %w", directory, err)
	}

	head, err := repo.Head()
	if err != nil {
		return "", fmt.Errorf("failed to get HEAD: %w", err)
	}

	branchName := head.Name().Short()
	log.Info("Current branch retrieved", "branch", branchName)

	return branchName, nil
}

// ListRemoteBranches lists branch names that exist in the remote repository
// without cloning it (equivalent to git ls-remote --heads).
func (p *GitProvider) ListRemoteBranches(ctx context.Context, repoURL string) ([]string, error) {
	log := ctrl.LoggerFrom(ctx).WithValues("repository", repoURL)
	log.Info("Listing remote branches")

	if err := checkRemoteURL(repoURL); err != nil {
		return nil, fmt.Errorf("failed to list remote references: %w", err)
	}

	repo, _ := git.Init(memory.NewStorage(), nil)

	remote, err := repo.CreateRemote(&config.RemoteConfig{
		Name: git.DefaultRemoteName,
		URLs: []string{repoURL},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create remote: %w", err)
	}

	refs, err := remote.ListContext(ctx, &git.ListOptions{
		Auth: p.getAuth(),
	})
	if err != nil {
		if errors.Is(err, transport.ErrEmptyRemoteRepository) {
			log.Info("Repository is empty, no branches found")
			return nil, nil
		}

		return nil, fmt.Errorf("failed to list remote references: %w", err)
	}

	branches := make([]string, 0, len(refs))

	for _, ref := range refs {
		if ref.Name().IsBranch() {
			branches = append(branches, ref.Name().Short())
		}
	}

	log.Info("Remote branches listed successfully", "count", len(branches))

	return branches, nil
}

// CheckPermissions checks if the repository is accessible with current credentials.
func (p *GitProvider) CheckPermissions(ctx context.Context, repoURL string) error {
	log := ctrl.LoggerFrom(ctx).WithValues("repository", repoURL)
	log.Info("Checking repository permissions")

	if err := checkRemoteURL(repoURL); err != nil {
		return err
	}

	// If no credentials provided, assume public repository
	if p.config.Token == "" {
		log.Info("No credentials provided, assuming public repository")
		return nil
	}

	// Create a temporary in-memory remote to test access
	repo, _ := git.Init(memory.NewStorage(), nil)

	remote, err := repo.CreateRemote(&config.RemoteConfig{
		Name: git.DefaultRemoteName,
		URLs: []string{repoURL},
	})
	if err != nil {
		return fmt.Errorf("failed to create remote: %w", err)
	}

	// Try to list references
	_, err = remote.ListContext(ctx, &git.ListOptions{
		Auth: p.getAuth(),
	})
	if err != nil {
		if errors.Is(err, transport.ErrEmptyRemoteRepository) {
			log.Info("Repository is empty but accessible")
			return nil
		}

		return fmt.Errorf("permission denied or repository not found: %w", err)
	}

	log.Info("Repository is accessible")

	return nil
}

// RemoveBranch removes a local branch.
func (p *GitProvider) RemoveBranch(ctx context.Context, directory, branchName string) error {
	log := ctrl.LoggerFrom(ctx).WithValues("directory", directory, "branch", branchName)
	log.Info("Removing branch")

	repo, err := git.PlainOpen(directory)
	if err != nil {
		return fmt.Errorf("failed to open repository at %q: %w", directory, err)
	}

	err = repo.Storer.RemoveReference(plumbing.NewBranchReferenceName(branchName))
	if err != nil {
		return fmt.Errorf("failed to remove branch: %w", err)
	}

	log.Info("Branch removed successfully")

	return nil
}

// Init initializes a new git repository.
func (p *GitProvider) Init(ctx context.Context, directory string) error {
	log := ctrl.LoggerFrom(ctx).WithValues("directory", directory)
	log.Info("Initializing repository")

	_, err := git.PlainInit(directory, false)
	if err != nil {
		return fmt.Errorf("failed to initialize repository: %w", err)
	}

	log.Info("Repository initialized successfully")

	return nil
}

// AddRemoteLink adds or updates the remote origin URL.
func (p *GitProvider) AddRemoteLink(ctx context.Context, directory, remoteURL string) error {
	log := ctrl.LoggerFrom(ctx).WithValues("directory", directory, "remoteURL", util.RedactURL(remoteURL))
	log.Info("Adding remote link")

	repo, err := git.PlainOpen(directory)
	if err != nil {
		return fmt.Errorf("failed to open repository at %q: %w", directory, err)
	}

	// Try to delete existing origin if it exists
	err = repo.DeleteRemote(git.DefaultRemoteName)
	if err != nil && !errors.Is(err, git.ErrRemoteNotFound) {
		return fmt.Errorf("failed to delete existing remote: %w", err)
	}

	// Create new origin
	_, err = repo.CreateRemote(&config.RemoteConfig{
		Name: git.DefaultRemoteName,
		URLs: []string{remoteURL},
	})
	if err != nil {
		return fmt.Errorf("failed to create remote: %w", err)
	}

	log.Info("Remote link added successfully")

	return nil
}
