package chain

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/go-git/go-git/v5/plumbing"
	metaV1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	codebaseutil "github.com/epam/edp-codebase-operator/v2/pkg/codebase"
	"github.com/epam/edp-codebase-operator/v2/pkg/gerrit"
	gitproviderv2 "github.com/epam/edp-codebase-operator/v2/pkg/git"
	"github.com/epam/edp-codebase-operator/v2/pkg/gitprovider"
	"github.com/epam/edp-codebase-operator/v2/pkg/util"
)

type PutProject struct {
	k8sClient             client.Client
	gerritClient          gerrit.Client
	gitApiProjectProvider func(gitServer *codebaseApi.GitServer, token string) (gitprovider.GitProjectProvider, error)
	gitProviderFactory    gitproviderv2.GitProviderFactory
	gitProviderNoAuth     gitproviderv2.Git
}

var (
	skipPutProjectStatuses = []string{
		util.ProjectPushedStatus,
		util.ProjectGitLabCIPushedStatus,
		util.ProjectTemplatesPushedStatus,
	}
	putProjectStrategies = []codebaseApi.Strategy{codebaseApi.Clone, codebaseApi.Create}
)

func NewPutProject(
	c client.Client,
	gerritProvider gerrit.Client,
	gitApiProjectProvider func(gitServer *codebaseApi.GitServer, token string) (gitprovider.GitProjectProvider, error),
	gitProviderFactory gitproviderv2.GitProviderFactory,
) *PutProject {
	return &PutProject{
		k8sClient:             c,
		gerritClient:          gerritProvider,
		gitApiProjectProvider: gitApiProjectProvider,
		gitProviderFactory:    gitProviderFactory,
		gitProviderNoAuth:     gitProviderFactory(gitproviderv2.Config{}),
	}
}

// TODO: Refactor this method to smaller methods. Currently it is too big and complex.
func (h *PutProject) ServeRequest(ctx context.Context, codebase *codebaseApi.Codebase) error {
	log := ctrl.LoggerFrom(ctx).WithValues("projectID", codebase.Spec.GetProjectID())

	if h.skip(ctx, codebase) {
		return nil
	}

	log.Info("Start putting project", "spec", codebase.Spec)

	err := setIntermediateSuccessFields(ctx, h.k8sClient, codebase, codebaseApi.RepositoryProvisioning)
	if err != nil {
		return fmt.Errorf("failed to update codebase %s status: %w", codebase.Name, err)
	}

	repoContext, err := GetGitRepositoryContext(ctx, h.k8sClient, codebase, h.gitProviderFactory)
	if err != nil {
		return h.handleError(codebase, err, "failed to get git repository context")
	}

	adopted, err := h.adoptPushedProject(ctx, codebase, repoContext)
	if err != nil {
		return h.handleError(codebase, err, "failed to adopt already pushed project")
	}

	if adopted {
		log.Info("Finish putting project (adopted previously pushed state)")

		return nil
	}

	err = h.initialProjectProvisioning(ctx, codebase, repoContext)
	if err != nil {
		return h.handleError(
			codebase,
			err,
			fmt.Sprintf("failed to perform initial provisioning of codebase %s", codebase.Name),
		)
	}

	if err = h.checkoutBranch(ctrl.LoggerInto(ctx, log), codebase, repoContext); err != nil {
		return h.handleError(codebase, err, "failed to checkout branch")
	}

	err = h.createProject(ctrl.LoggerInto(ctx, log), codebase, repoContext)
	if err != nil {
		return h.handleError(codebase, err, "failed to create project")
	}

	if err = updateGitStatusWithPatch(
		ctx,
		h.k8sClient,
		codebase,
		codebaseApi.RepositoryProvisioning,
		util.ProjectPushedStatus,
	); err != nil {
		return err
	}

	log.Info("Finish putting project")

	return nil
}

func (*PutProject) skip(ctx context.Context, codebase *codebaseApi.Codebase) bool {
	log := ctrl.LoggerFrom(ctx)

	if !slices.Contains(putProjectStrategies, codebase.Spec.Strategy) {
		log.Info("Skip putting project to repository for non-clone or non-create strategy")
		return true
	}

	if slices.Contains(skipPutProjectStatuses, codebase.Status.Git) {
		log.Info("Skipping putting project, it has been already pushed")
		return true
	}

	return false
}

func (*PutProject) handleError(codebase *codebaseApi.Codebase, err error, message string) error {
	setFailedFields(codebase, codebaseApi.RepositoryProvisioning, err.Error())
	return fmt.Errorf("%s: %w", message, err)
}

func (h *PutProject) createProject(
	ctx context.Context,
	codebase *codebaseApi.Codebase,
	repoContext *GitRepositoryContext,
) error {
	if repoContext.GitServer.Spec.GitProvider == codebaseApi.GitProviderGerrit {
		err := h.createGerritProject(ctx, repoContext, codebase.Spec.GetProjectID())
		if err != nil {
			return fmt.Errorf("failed to create project in Gerrit for codebase %s: %w", codebase.Name, err)
		}
	} else {
		if err := h.createGitThirdPartyProject(ctx, repoContext, codebase); err != nil {
			return err
		}
	}

	// The remote branch, not local state, records a push. A retry after a later
	// failure (default-branch call, status patch, operator crash) regenerates
	// local history. Record intent only when the remote default branch is
	// absent: on retry, "in progress + branch present" then means this
	// provisioning pushed it.
	// A batched push in progress owns the remote default branch: it was absent before the first batch.
	if codebase.Status.Git != util.ProjectBatchedPushInProgressStatus {
		remoteBranchAbsent, err := h.remoteDefaultBranchAbsent(ctx, codebase, repoContext)
		if err != nil {
			return err
		}

		if !remoteBranchAbsent {
			// The remote default branch holds history this provisioning did not push;
			// the regenerated local history does not contain it. Refuse to push.
			return fmt.Errorf(
				"remote repository already contains default branch %s with history not pushed by this provisioning; "+
					"refusing to overwrite it - remove the remote branch or onboard the repository with the import strategy",
				codebase.Spec.DefaultBranch,
			)
		}
	}

	batched := pushesInBatches(codebase, repoContext)
	inProgressStatus := util.ProjectPushInProgressStatus

	if batched {
		inProgressStatus = util.ProjectBatchedPushInProgressStatus
	}

	if err := updateGitStatusWithPatch(
		ctx,
		h.k8sClient,
		codebase,
		codebaseApi.RepositoryProvisioning,
		inProgressStatus,
	); err != nil {
		return err
	}

	if err := h.pushProject(ctx, codebase, repoContext, batched); err != nil {
		return err
	}

	if batched {
		if err := updateGitStatusWithPatch(
			ctx,
			h.k8sClient,
			codebase,
			codebaseApi.RepositoryProvisioning,
			util.ProjectPushCompletedStatus,
		); err != nil {
			return err
		}
	}

	return h.setDefaultBranch(ctx, repoContext, codebase)
}

// remoteDefaultBranchAbsent reports whether the codebase default branch does
// not exist on the remote project (an empty or missing repository counts as
// absent). Transport failures propagate as errors: guessing "absent" on a
// network blip would regenerate history against a remote that may already
// hold the previous push.
func (h *PutProject) remoteDefaultBranchAbsent(
	ctx context.Context,
	codebase *codebaseApi.Codebase,
	repoContext *GitRepositoryContext,
) (bool, error) {
	_, err := repoContext.Access.Git().ResolveRemoteReference(ctx, repoContext.RepoGitUrl, codebase.Spec.DefaultBranch)
	if err == nil {
		return false, nil
	}

	if errors.Is(err, gitproviderv2.ErrReferenceNotFound) {
		return true, nil
	}

	return false, fmt.Errorf("failed to check remote default branch: %w", err)
}

// adoptPushedProject resumes provisioning wedged between a successful push and
// the final status patch. ProjectPushInProgressStatus is set only after the
// remote default branch was verified absent, so finding it present now proves
// the interrupted push landed: skip regeneration and re-run only the
// idempotent default-branch setup. A still-absent branch means the push never
// completed and full provisioning must run again.
// A batched push creates the remote default branch before it completes: the branch does
// not prove that the push landed.
func (h *PutProject) adoptPushedProject(
	ctx context.Context,
	codebase *codebaseApi.Codebase,
	repoContext *GitRepositoryContext,
) (bool, error) {
	log := ctrl.LoggerFrom(ctx)

	switch {
	case codebase.Status.Git == util.ProjectPushCompletedStatus:
		log.Info("Batched push is complete, adopting it")
	case codebase.Status.Git == util.ProjectBatchedPushInProgressStatus:
		log.Info("Batched push was in progress, continuing it")

		return false, nil
	case codebase.Status.Git != util.ProjectPushInProgressStatus:
		return false, nil
	default:
		log.Info("Push was in progress, checking whether it landed on the remote")

		absent, err := h.remoteDefaultBranchAbsent(ctx, codebase, repoContext)
		if err != nil {
			return false, err
		}

		if absent {
			log.Info("Interrupted push never landed, re-running full provisioning")

			return false, nil
		}

		log.Info("Interrupted push landed on the remote, adopting it")
	}

	if err := h.setDefaultBranch(ctx, repoContext, codebase); err != nil {
		return false, err
	}

	if err := updateGitStatusWithPatch(
		ctx,
		h.k8sClient,
		codebase,
		codebaseApi.RepositoryProvisioning,
		util.ProjectPushedStatus,
	); err != nil {
		return false, err
	}

	return true, nil
}

// A batched push in progress stays batched after a switch to nameSshKeySecret: a single push
// leaves the temporary branches on the remote and fails when a remote branch is ahead.
func pushesInBatches(codebase *codebaseApi.Codebase, repoContext *GitRepositoryContext) bool {
	if codebase.Status.Git == util.ProjectBatchedPushInProgressStatus {
		return true
	}

	return codebase.Spec.Strategy == codebaseApi.Clone &&
		!codebase.Spec.EmptyProject &&
		repoContext.Access.Mode() == codebaseApi.GitServerModeHTTPS
}

func (h *PutProject) replaceDefaultBranch(
	ctx context.Context,
	g gitproviderv2.Git,
	directory,
	defaultBranchName,
	newBranchName string,
) error {
	log := ctrl.LoggerFrom(ctx).
		WithValues("defaultBranch", defaultBranchName, "newBranch", newBranchName)

	log.Info("Replacing default branch with new one")
	log.Info("Removing default branch")

	if err := g.RemoveBranch(ctx, directory, defaultBranchName); err != nil {
		return fmt.Errorf("failed to remove default branch %s: %w", defaultBranchName, err)
	}

	log.Info("Creating new branch")

	if err := g.CreateChildBranch(ctx, directory, newBranchName, defaultBranchName); err != nil {
		return fmt.Errorf("failed to create child branch: %w", err)
	}

	log.Info("Branch has been successfully created")

	return nil
}

func (h *PutProject) pushProject(
	ctx context.Context,
	codebase *codebaseApi.Codebase,
	repoContext *GitRepositoryContext,
	batched bool,
) error {
	log := ctrl.LoggerFrom(ctx).WithValues("gitProvider", repoContext.GitServer.Spec.GitProvider)

	log.Info("Start pushing project")
	log.Info("Start adding remote link")

	gitProvider := repoContext.Access.Git()

	if err := gitProvider.AddRemoteLink(
		ctx,
		repoContext.WorkDir,
		repoContext.Access.RepositoryURL(codebase.Spec.GetProjectID()),
	); err != nil {
		return fmt.Errorf("failed to add remote link: %w", err)
	}

	log.Info("Start pushing changes and tags into git")

	if batched {
		return pushProjectInBatches(ctx, codebase, repoContext)
	}

	if err := gitProvider.Push(
		ctx,
		repoContext.WorkDir,
		gitproviderv2.RefSpecPushAllBranches,
		gitproviderv2.RefSpecPushAllTags,
	); err != nil {
		return fmt.Errorf("failed to push changes and tags into git: %w", err)
	}

	log.Info("Project has been pushed successfully")

	return nil
}

func pushProjectInBatches(
	ctx context.Context,
	codebase *codebaseApi.Codebase,
	repoContext *GitRepositoryContext,
) error {
	log := ctrl.LoggerFrom(ctx)

	remoteAhead, err := repoContext.Access.PushRepository(ctx, repoContext.WorkDir, codebase.Spec.DefaultBranch)
	if errors.Is(err, gitproviderv2.ErrReferenceRejected) {
		return fmt.Errorf("failed to push changes and tags into git: "+
			"if the repository on the GitServer has other history than the cloned repository, "+
			"delete the repository on the GitServer, it is created again: %w", err)
	}

	if err != nil {
		return fmt.Errorf("failed to push changes and tags into git: %w", err)
	}

	log.Info("Project has been pushed successfully")

	if !remoteAhead {
		return nil
	}

	// The next chain steps push all branches of the work directory: the remote refuses those behind it.
	log.Info("Remote branches are ahead, deleting the work directory", "directory", repoContext.WorkDir)

	return deleteWorkDirectory(repoContext.WorkDir)
}

func (h *PutProject) createGerritProject(
	ctx context.Context,
	repoContext *GitRepositoryContext,
	projectName string,
) error {
	log := ctrl.LoggerFrom(ctx)

	log.Info("Start creating project in Gerrit")

	creds, err := repoContext.Access.Credentials(ctx)
	if err != nil {
		return err
	}

	projectExist, err := h.gerritClient.CheckProjectExist(
		creds.SSH.Port,
		creds.SSH.Key,
		creds.SSH.Host,
		creds.SSH.User,
		projectName,
		log,
	)
	if err != nil {
		return fmt.Errorf("failed to check if project exist in Gerrit: %w", err)
	}

	if projectExist {
		log.Info("Skip creating project in Gerrit, project already exists")
		return nil
	}

	creds, err = repoContext.Access.Credentials(ctx)
	if err != nil {
		return err
	}

	err = h.gerritClient.CreateProject(
		creds.SSH.Port,
		creds.SSH.Key,
		creds.SSH.Host,
		creds.SSH.User,
		projectName,
		log,
	)
	if err != nil {
		return fmt.Errorf("failed to create gerrit project: %w", err)
	}

	log.Info("Project created in Gerrit")

	return nil
}

func (h *PutProject) checkoutBranch(
	ctx context.Context,
	codebase *codebaseApi.Codebase,
	repoContext *GitRepositoryContext,
) error {
	log := ctrl.LoggerFrom(ctx).WithValues(
		"defaultBranch",
		codebase.Spec.DefaultBranch,
		"branchToCopy",
		codebase.Spec.BranchToCopyInDefaultBranch,
	)

	gitProvider := repoContext.Access.Git()
	origin := gitProvider

	if codebase.Spec.Strategy == codebaseApi.Clone {
		var err error

		origin, err = h.sourceGit(ctx, codebase)
		if err != nil {
			return err
		}
	}

	if codebase.Spec.BranchToCopyInDefaultBranch != "" &&
		codebase.Spec.DefaultBranch != codebase.Spec.BranchToCopyInDefaultBranch {
		log.Info("Start checkout branch to copy")

		if err := CheckoutBranch(
			ctx,
			codebase.Spec.BranchToCopyInDefaultBranch,
			repoContext,
			codebase,
			origin,
		); err != nil {
			return fmt.Errorf("failed to checkout branch to copy %s: %w", codebase.Spec.BranchToCopyInDefaultBranch, err)
		}

		log.Info("Start replace default branch")

		if err := h.replaceDefaultBranch(
			ctx,
			gitProvider,
			repoContext.WorkDir,
			codebase.Spec.DefaultBranch,
			codebase.Spec.BranchToCopyInDefaultBranch,
		); err != nil {
			return fmt.Errorf(
				"failed to replace default branch %s with %s: %w",
				codebase.Spec.DefaultBranch,
				codebase.Spec.BranchToCopyInDefaultBranch,
				err,
			)
		}

		return nil
	}

	log.Info("Start checkout branch")

	if err := CheckoutBranch(
		ctx,
		codebase.Spec.DefaultBranch,
		repoContext,
		codebase,
		origin,
	); err != nil {
		return fmt.Errorf("failed to checkout default branch %s: %w", codebase.Spec.DefaultBranch, err)
	}

	// Repositories whose history the operator authored (create strategy squashes
	// history, emptyProject inits from scratch) carry go-git's hardcoded init
	// branch alongside the default branch just checked out. Drop it before the
	// refs/heads/* push, or the remote receives a stray branch. Cloned histories
	// are never touched: their branch of the same name belongs to the source repo.
	initBranch := plumbing.Master.Short()
	if (codebase.Spec.Strategy == codebaseApi.Create || codebase.Spec.EmptyProject) &&
		codebase.Spec.DefaultBranch != initBranch {
		if err := gitProvider.RemoveBranch(ctx, repoContext.WorkDir, initBranch); err != nil {
			return fmt.Errorf("failed to remove init branch %s: %w", initBranch, err)
		}
	}

	log.Info("Checkout branch finished")

	return nil
}

func (h *PutProject) createGitThirdPartyProject(
	ctx context.Context,
	repoContext *GitRepositoryContext,
	codebase *codebaseApi.Codebase,
) error {
	gitServer := repoContext.GitServer
	log := ctrl.LoggerFrom(ctx).WithValues("gitProvider", gitServer.Spec.GitProvider)

	log.Info("Start creating project in git provider")

	gitProvider, creds, err := newAPIClient(ctx, gitServer, repoContext.Access, h.gitApiProjectProvider)
	if err != nil {
		return err
	}

	projectName := codebase.Spec.GetProjectID()

	projectExists, err := gitProvider.ProjectExists(
		ctx,
		gitprovider.GetGitProviderAPIURL(gitServer),
		creds.Token,
		projectName,
	)
	if err != nil {
		return fmt.Errorf("failed to check if project exists: %w", err)
	}

	if projectExists {
		log.Info("Skip creating project in git provider, project already exists")

		return nil
	}

	gitProvider, creds, err = newAPIClient(ctx, gitServer, repoContext.Access, h.gitApiProjectProvider)
	if err != nil {
		return err
	}

	if err = gitProvider.CreateProject(
		ctx,
		gitprovider.GetGitProviderAPIURL(gitServer),
		creds.Token,
		projectName,
		gitprovider.RepositorySettings{
			IsPrivate: codebase.Spec.Private,
		},
	); err != nil {
		return fmt.Errorf("failed to create project: %w", err)
	}

	log.Info("Project created in git provider")

	return nil
}

func (h *PutProject) setDefaultBranch(
	ctx context.Context,
	repoContext *GitRepositoryContext,
	codebase *codebaseApi.Codebase,
) error {
	gitServer := repoContext.GitServer
	log := ctrl.LoggerFrom(ctx).WithValues("gitProvider", gitServer.Spec.GitProvider)

	log.Info("Start setting default branch", "defaultBranch", codebase.Spec.DefaultBranch)

	if gitServer.Spec.GitProvider == codebaseApi.GitProviderGerrit {
		log.Info("Set HEAD to default branch in Gerrit")

		creds, err := repoContext.Access.Credentials(ctx)
		if err != nil {
			return err
		}

		err = h.gerritClient.SetHeadToBranch(
			creds.SSH.Port,
			creds.SSH.Key,
			creds.SSH.Host,
			creds.SSH.User,
			codebase.Spec.GetProjectID(),
			codebase.Spec.DefaultBranch,
			log,
		)
		if err != nil {
			return fmt.Errorf(
				"set remote HEAD for codebase %s to default branch %s has been failed: %w",
				codebase.Spec.GetProjectID(),
				codebase.Spec.DefaultBranch,
				err,
			)
		}

		log.Info("Set HEAD to default branch in Gerrit has been finished")

		return nil
	}

	log.Info("Set default branch in git provider")

	gitProvider, creds, err := newAPIClient(ctx, gitServer, repoContext.Access, h.gitApiProjectProvider)
	if err != nil {
		return err
	}

	if err = gitProvider.SetDefaultBranch(
		ctx,
		gitprovider.GetGitProviderAPIURL(gitServer),
		creds.Token,
		codebase.Spec.GetProjectID(),
		codebase.Spec.DefaultBranch,
	); err != nil {
		if errors.Is(err, gitprovider.ErrApiNotSupported) {
			// We can skip this error, because it is not supported by Git provider.
			// And this is not critical for the whole process.
			log.Info("Setting default branch is not supported by Git provider. Set it manually if needed")

			return nil
		}

		return fmt.Errorf("failed to set default branch: %w", err)
	}

	log.Info("Default branch has been set")

	return nil
}

func (h *PutProject) sourceGit(ctx context.Context, codebase *codebaseApi.Codebase) (gitproviderv2.Git, error) {
	username, password, _, err := codebaseutil.GetRepositoryCredentialsIfExists(ctx, codebase, h.k8sClient)
	if err != nil {
		return nil, fmt.Errorf("failed to get repository credentials for project provisioning: %w", err)
	}

	return h.gitProviderFactory(gitproviderv2.Config{Username: username, Token: password}), nil
}

func (*PutProject) tryToCloneRepo(
	ctx context.Context,
	gitProvider gitproviderv2.Git,
	repoUrl string,
	repoContext *GitRepositoryContext,
) error {
	log := ctrl.LoggerFrom(ctx).WithValues("dest", repoContext.WorkDir, "repoUrl", repoUrl)

	log.Info("Start cloning repository")

	if util.DoesDirectoryExist(filepath.Join(repoContext.WorkDir, ".git")) {
		log.Info("Repository already exists")

		// After an interrupted push, origin is the GitServer repository: a checkout would fetch
		// from it with the clone credentials.
		if err := gitProvider.AddRemoteLink(ctx, repoContext.WorkDir, repoUrl); err != nil {
			return fmt.Errorf("failed to set origin to the cloned repository: %w", err)
		}

		return nil
	}

	if err := gitProvider.Clone(ctx, repoUrl, repoContext.WorkDir); err != nil {
		return fmt.Errorf("failed to clone repository: %w", err)
	}

	log.Info("Repository has been cloned")

	return nil
}

func (h *PutProject) squashCommits(ctx context.Context, workDir string, strategy codebaseApi.Strategy) error {
	log := ctrl.LoggerFrom(ctx).WithValues("dest", workDir, "strategy", strategy)

	if strategy != codebaseApi.Create {
		return nil
	}

	log.Info("Start squashing commits")

	err := os.RemoveAll(filepath.Join(workDir, ".git"))
	if err != nil {
		return fmt.Errorf("failed to remove .git folder: %w", err)
	}

	if err := h.gitProviderNoAuth.Init(ctx, workDir); err != nil {
		return fmt.Errorf("failed to create git repository: %w", err)
	}

	if err := h.gitProviderNoAuth.Commit(ctx, workDir, "Initial commit"); err != nil {
		return fmt.Errorf("failed to commit all default content: %w", err)
	}

	log.Info("Commits have been squashed")

	return nil
}

func (h *PutProject) initialProjectProvisioning(
	ctx context.Context,
	codebase *codebaseApi.Codebase,
	repoContext *GitRepositoryContext,
) error {
	if err := util.CreateDirectory(repoContext.WorkDir); err != nil {
		return h.handleError(codebase, err, fmt.Sprintf("failed to create dir %q", repoContext.WorkDir))
	}

	if codebase.Spec.EmptyProject {
		return h.emptyProjectProvisioning(ctx, repoContext)
	}

	return h.notEmptyProjectProvisioning(ctx, codebase, repoContext)
}

func (h *PutProject) emptyProjectProvisioning(
	ctx context.Context,
	repoContext *GitRepositoryContext,
) error {
	log := ctrl.LoggerFrom(ctx)

	log.Info("Initialing empty git repository")

	// A workdir surviving a partial earlier attempt would make Init fail with
	// "repository already exists"; regenerating is safe because this path only
	// runs when nothing reached the remote yet.
	if err := os.RemoveAll(filepath.Join(repoContext.WorkDir, ".git")); err != nil {
		return fmt.Errorf("failed to remove stale .git folder: %w", err)
	}

	if err := h.gitProviderNoAuth.Init(ctx, repoContext.WorkDir); err != nil {
		return fmt.Errorf("failed to create empty git repository: %w", err)
	}

	log.Info("Making initial commit")

	if err := h.gitProviderNoAuth.Commit(
		ctx,
		repoContext.WorkDir,
		"Initial commit",
		gitproviderv2.CommitAllowEmpty(),
	); err != nil {
		return fmt.Errorf("failed to create Initial commit: %w", err)
	}

	return nil
}

func (h *PutProject) notEmptyProjectProvisioning(
	ctx context.Context,
	codebase *codebaseApi.Codebase,
	repoContext *GitRepositoryContext,
) error {
	log := ctrl.LoggerFrom(ctx)

	log.Info("Start initial provisioning for non-empty project")

	repoUrl, err := util.GetRepoUrlForClone(codebase)
	if err != nil {
		return fmt.Errorf("failed to build repo url: %w", err)
	}

	source, err := h.sourceGit(ctx, codebase)
	if err != nil {
		return err
	}

	if err = h.tryToCloneRepo(ctx, source, repoUrl, repoContext); err != nil {
		return fmt.Errorf("failed to clone template project: %w", err)
	}

	if err = h.squashCommits(ctx, repoContext.WorkDir, codebase.Spec.Strategy); err != nil {
		return fmt.Errorf("failed to squash commits in a template repo: %w", err)
	}

	return nil
}

func setFailedFields(c *codebaseApi.Codebase, a codebaseApi.ActionType, message string) {
	// Set WebHookRef from WebHookID for backward compatibility.
	webHookRef := c.Status.WebHookRef
	if webHookRef == "" && c.Status.WebHookID != 0 {
		webHookRef = strconv.Itoa(c.Status.WebHookID)
	}

	c.Status = codebaseApi.CodebaseStatus{
		Status:          util.StatusFailed,
		Available:       false,
		LastTimeUpdated: metaV1.Now(),
		Username:        "system",
		Action:          a,
		Result:          codebaseApi.Error,
		DetailedMessage: message,
		Value:           "failed",
		FailureCount:    c.Status.FailureCount,
		Git:             c.Status.Git,
		WebHookID:       c.Status.WebHookID,
		WebHookRef:      webHookRef,
		GitWebUrl:       c.Status.GitWebUrl,
	}
}
