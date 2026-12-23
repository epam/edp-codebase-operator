package v2

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	ctrl "sigs.k8s.io/controller-runtime"
)

const (
	maxPushAttempts = 3
	// maxBatchRefs keeps a push or fetch that names its references within the command line limit.
	maxBatchRefs      = 500
	defaultRetryDelay = 10 * time.Second
	// temporaryBranchPrefix starts the name of a branch that carries commits of no local branch to the remote.
	temporaryBranchPrefix = "krci-import/"
)

type BatchPusher struct {
	git        Git
	maxBytes   int64
	local      *CLIGitProvider
	retryDelay time.Duration
}

// git is called once per attempt: a client that reads its token in each call uses a new token for
// each push. maxBytes limits one push.
func NewBatchPusher(git Git, maxBytes int64) *BatchPusher {
	return &BatchPusher{
		git:        git,
		maxBytes:   maxBytes,
		local:      NewCLIGitProvider(Config{}),
		retryDelay: defaultRetryDelay,
	}
}

// Push makes every local branch and tag of directory exist on origin. It never forces a reference.
//   - Up to the limit, with no branch of origin ahead: one push of everything, atomic when the remote
//     supports it.
//   - Over the limit: first-parent batches of defaultBranch, then groups of branches, then tags.
//     Until Push returns nil, a branch on the remote can point to an ancestor of the local branch.
//   - A branch of origin that contains the local branch counts as pushed. remoteAhead is true when origin
//     has such a branch with more commits: a push of all branches of directory is then refused.
//   - Only what origin lacks is sent. After a failure, a new call continues from the state of origin.
//   - A merge or a tag that brings history over the limit is split through temporary branches
//     krci-import/<commit>. The call that completes the push deletes them. If the remote refuses the
//     delete, the branches stay and Push returns nil.
//   - ErrPackTooLarge from the remote halves the limit for the rest of the call. A single commit is pushed
//     as is, and fails with ErrPackTooLarge if the remote refuses it.
//   - ErrReferenceRejected fails at once. Other errors fail after maxPushAttempts attempts of a batch.
func (b *BatchPusher) Push(ctx context.Context, directory, defaultBranch string) (remoteAhead bool, err error) {
	log := ctrl.LoggerFrom(ctx).WithValues("directory", directory)

	origin, err := b.local.originURL(ctx, directory)
	if err != nil {
		return false, fmt.Errorf("failed to push: %w", err)
	}

	local, err := b.localReferences(ctx, directory, defaultBranch)
	if err != nil {
		return false, err
	}

	remote, err := b.git.ListRemoteReferences(ctx, origin)
	if err != nil {
		return false, fmt.Errorf("failed to list remote references: %w", err)
	}

	ahead, err := b.branchesAhead(ctx, directory, local, remote)
	if err != nil {
		return false, err
	}

	limit := b.maxBytes

	for {
		pending := slices.DeleteFunc(slices.Clone(local), func(r reference) bool {
			return remote[r.name] == r.hash || ahead[r.name]
		})
		if len(pending) == 0 {
			log.Info("All branches and tags are on the remote")

			return len(ahead) > 0, b.deleteTemporaryBranches(ctx, directory, local, remote)
		}

		plan := batchPlan{local: b.local, directory: directory, remote: remote, limit: limit, named: len(ahead) > 0}

		batch, err := plan.next(ctx, pending)
		if err != nil {
			return false, fmt.Errorf("failed to plan the next push: %w", err)
		}

		log.Info("Pushing batch", "bytes", batch.size, "limit", limit, "references", len(batch.updates))

		err = b.pushBatch(ctx, directory, batch)
		if errors.Is(err, ErrPackTooLarge) && batch.divisible {
			limit = batch.size / 2

			log.Info("Remote refused the size of the push, lowering the limit", "limit", limit)

			continue
		}

		if err != nil {
			return false, err
		}

		for _, r := range batch.updates {
			remote[r.name] = r.hash
		}
	}
}

// branchesAhead fetches the remote tips that directory does not have.
func (b *BatchPusher) branchesAhead(
	ctx context.Context,
	directory string,
	local []reference,
	remote map[string]string,
) (map[string]bool, error) {
	var moved []reference

	var unknown []string

	for _, r := range local {
		hash, ok := remote[r.name]
		if !ok || hash == r.hash || !r.isBranch() {
			continue
		}

		moved = append(moved, r)

		err := b.local.runLocal(ctx, "-C", directory, "cat-file", "-e", hash)
		if err != nil && !hasExitCode(err, 1) {
			return nil, fmt.Errorf("failed to look up the remote tip of %s: %w", r.name, err)
		}

		if err != nil {
			unknown = append(unknown, r.name)
		}
	}

	for names := range slices.Chunk(unknown, maxBatchRefs) {
		if err := b.git.FetchObjects(ctx, directory, names...); err != nil {
			return nil, fmt.Errorf("failed to compare the branches with the remote: %w", err)
		}
	}

	ahead := map[string]bool{}

	for _, r := range moved {
		err := b.local.runLocal(ctx, "-C", directory, "merge-base", "--is-ancestor", r.hash, remote[r.name])
		if err != nil && !hasExitCode(err, 1) {
			return nil, fmt.Errorf("failed to compare %s with the remote: %w", r.name, err)
		}

		if err == nil {
			ahead[r.name] = true
		}
	}

	return ahead, nil
}

// A local branch under the prefix belongs to the source repository. A refused delete does not fail the
// push: a repeated call gets the same answer.
func (b *BatchPusher) deleteTemporaryBranches(
	ctx context.Context,
	directory string,
	local []reference,
	remote map[string]string,
) error {
	batch := pushBatch{}
	prefix := plumbing.NewBranchReferenceName(temporaryBranchPrefix).String()

	for name := range remote {
		own := slices.ContainsFunc(local, func(r reference) bool { return r.name == name })
		if !own && strings.HasPrefix(name, prefix) {
			batch.refspecs = append(batch.refspecs, ":"+name)
		}
	}

	if len(batch.refspecs) == 0 {
		return nil
	}

	slices.Sort(batch.refspecs)

	err := b.pushBatch(ctx, directory, batch)
	if errors.Is(err, ErrReferenceRejected) {
		ctrl.LoggerFrom(ctx).Error(err, "Remote refused to delete the temporary branches. Delete them manually",
			"prefix", temporaryBranchPrefix, "branches", len(batch.refspecs))

		return nil
	}

	if err != nil {
		return fmt.Errorf("failed to delete temporary branches: %w", err)
	}

	return nil
}

func (b *BatchPusher) pushBatch(ctx context.Context, directory string, batch pushBatch) error {
	for attempt := 1; ; attempt++ {
		err := b.git.Push(ctx, directory, batch.refspecs...)
		if err == nil {
			return nil
		}

		if errors.Is(err, ErrPackTooLarge) || errors.Is(err, ErrReferenceRejected) ||
			ctx.Err() != nil || attempt == maxPushAttempts {
			return err
		}

		ctrl.LoggerFrom(ctx).Info("Push failed, trying again", "attempt", attempt, "error", err.Error())

		select {
		case <-ctx.Done():
			return errors.Join(ctx.Err(), err)
		case <-time.After(b.retryDelay):
		}
	}
}

// localReferences lists defaultBranch, then the other branches, then the tags.
func (b *BatchPusher) localReferences(
	ctx context.Context,
	directory, defaultBranch string,
) ([]reference, error) {
	out := &bytes.Buffer{}

	err := b.local.run(ctx, gitEnv(), nil, out, "-C", directory, "for-each-ref",
		"--format=%(objectname) %(refname)", "refs/heads", "refs/tags")
	if err != nil {
		return nil, fmt.Errorf("failed to list local references: %w", err)
	}

	var refs []reference

	for line := range strings.Lines(out.String()) {
		hash, name, _ := strings.Cut(strings.TrimSpace(line), " ")
		refs = append(refs, reference{name: name, hash: hash})
	}

	defaultRef := plumbing.NewBranchReferenceName(defaultBranch).String()
	i := slices.IndexFunc(refs, func(r reference) bool { return r.name == defaultRef })

	if i > 0 {
		r := refs[i]
		refs = slices.Insert(slices.Delete(refs, i, i+1), 0, r)
	}

	return refs, nil
}

type reference struct{ name, hash string }

func (r reference) isBranch() bool {
	return plumbing.ReferenceName(r.name).IsBranch()
}

type pushBatch struct {
	refspecs []string
	// updates is the state of the remote references after the push.
	updates []reference
	// size is the disk usage of the objects that the remote lacks.
	size int64
	// divisible is false when a lower limit gives the same batch.
	divisible bool
}

type batchPlan struct {
	local     *CLIGitProvider
	directory string
	remote    map[string]string
	limit     int64
	// named is true when a branch of origin is ahead: the remote refuses a push of all local branches.
	named bool
}

// pending must not be empty.
func (p *batchPlan) next(ctx context.Context, pending []reference) (pushBatch, error) {
	size, err := p.size(ctx, pending)
	if err != nil {
		return pushBatch{}, err
	}

	if size <= p.limit && p.named {
		return p.groupBatch(ctx, pending)
	}

	if size <= p.limit {
		return pushBatch{
			refspecs:  []string{RefSpecPushAllBranches, RefSpecPushAllTags},
			updates:   pending,
			size:      size,
			divisible: size > 0,
		}, nil
	}

	size, err = p.size(ctx, pending[:1])
	if err != nil {
		return pushBatch{}, err
	}

	if size > p.limit {
		return p.historyBatch(ctx, pending[0])
	}

	return p.groupBatch(ctx, pending)
}

// One batch holds branches or tags, never both. pending[0] must fit the limit.
func (p *batchPlan) groupBatch(ctx context.Context, pending []reference) (pushBatch, error) {
	branches := pending[0].isBranch()

	n := slices.IndexFunc(pending, func(r reference) bool { return r.isBranch() != branches })
	if n < 0 {
		n = len(pending)
	}

	n = min(n, maxBatchRefs)

	for {
		size, err := p.size(ctx, pending[:n])
		if err != nil {
			return pushBatch{}, err
		}

		if size <= p.limit || n == 1 {
			return newBatch(size, size > 0, pending[:n]...), nil
		}

		n /= 2
	}
}

// ref is over the limit. First-parent commits of a branch go to that branch, all other commits to a
// temporary branch.
func (p *batchPlan) historyBatch(ctx context.Context, ref reference) (pushBatch, error) {
	tip, err := p.revParse(ctx, ref.hash+"^{commit}")
	if hasExitCode(err, 1) {
		// A tag of a tree or a blob has no history.
		return p.wholeBatch(ctx, ref)
	}

	if err != nil {
		return pushBatch{}, err
	}

	for direct := ref.isBranch(); ; direct = false {
		commit, size, err := p.oldestCommits(ctx, tip)
		if err != nil {
			return pushBatch{}, err
		}

		if size > p.limit {
			merged, err := p.missingParent(ctx, commit)
			if err != nil {
				return pushBatch{}, err
			}

			if merged != "" {
				tip = merged

				continue
			}
		}

		name := ref.name
		if !direct {
			name = plumbing.NewBranchReferenceName(temporaryBranchPrefix + commit).String()
		}

		return newBatch(size, size <= p.limit, reference{name: name, hash: commit}), nil
	}
}

func (p *batchPlan) wholeBatch(ctx context.Context, ref reference) (pushBatch, error) {
	size, err := p.size(ctx, []reference{ref})
	if err != nil {
		return pushBatch{}, err
	}

	return newBatch(size, false, ref), nil
}

// oldestCommits returns a first-parent commit of tip up to which the missing history fits the limit,
// and its size. If none fits, it returns the oldest missing commit.
func (p *batchPlan) oldestCommits(ctx context.Context, tip string) (commit string, size int64, err error) {
	branch := []reference{{hash: tip}}

	total, err := p.size(ctx, branch)
	if err != nil {
		return "", 0, err
	}

	if total <= p.limit {
		return tip, total, nil
	}

	commits, err := p.revList(ctx, branch, "--first-parent", "--count")
	if err != nil {
		return "", 0, err
	}

	step := max(1, int64(float64(commits)*float64(p.limit)/float64(total)))

	for {
		commit, err = p.revParse(ctx, fmt.Sprintf("%s~%d", tip, commits-step))
		if err != nil {
			return "", 0, err
		}

		size, err = p.size(ctx, []reference{{hash: commit}})
		if err != nil {
			return "", 0, err
		}

		if size <= p.limit || step == 1 {
			return commit, size, nil
		}

		step /= 2
	}
}

// missingParent returns "" when the remote has every parent.
func (p *batchPlan) missingParent(ctx context.Context, commit string) (string, error) {
	parents, err := p.local.outputLocal(ctx, "-C", p.directory, "rev-parse", commit+"^@")
	if err != nil {
		return "", fmt.Errorf("failed to list the parents of %s: %w", commit, err)
	}

	for parent := range strings.FieldsSeq(parents) {
		missing, err := p.revList(ctx, []reference{{hash: parent}}, "--count")
		if err != nil {
			return "", err
		}

		if missing > 0 {
			return parent, nil
		}
	}

	return "", nil
}

// The error has exit code 1 if revision does not exist.
func (p *batchPlan) revParse(ctx context.Context, revision string) (string, error) {
	out, err := p.local.outputLocal(ctx, "-C", p.directory, "rev-parse", "--verify", "--quiet", revision)
	if err != nil {
		return "", fmt.Errorf("failed to resolve %s: %w", revision, err)
	}

	return strings.TrimSpace(out), nil
}

func newBatch(size int64, divisible bool, updates ...reference) pushBatch {
	batch := pushBatch{updates: updates, size: size, divisible: divisible}
	for _, r := range updates {
		batch.refspecs = append(batch.refspecs, r.hash+":"+r.name)
	}

	return batch
}

func (p *batchPlan) size(ctx context.Context, refs []reference) (int64, error) {
	return p.revList(ctx, refs, "--objects", "--disk-usage")
}

// options must make rev-list print one number. Remote objects that the local repository does not have
// are ignored.
func (p *batchPlan) revList(ctx context.Context, refs []reference, options ...string) (int64, error) {
	revs := &bytes.Buffer{}

	for _, r := range refs {
		fmt.Fprintln(revs, r.hash)
	}

	for _, hash := range p.remote {
		fmt.Fprintln(revs, "^"+hash)
	}

	out := &bytes.Buffer{}

	args := append([]string{"-C", p.directory, "rev-list", "--ignore-missing", "--stdin"}, options...)

	if err := p.local.run(ctx, gitEnv(), revs, out, args...); err != nil {
		return 0, fmt.Errorf("failed to walk the local history: %w", err)
	}

	n, err := strconv.ParseInt(strings.TrimSpace(out.String()), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("failed to read git rev-list output: %w", err)
	}

	return n, nil
}
