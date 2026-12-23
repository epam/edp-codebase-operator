package v2

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/epam/edp-codebase-operator/v2/pkg/git/gittest"
)

const commitSize = 100_000

func TestCLIGitProvider_Push_HTTPSUsesHTTP11(t *testing.T) {
	srv := gittest.NewServer(t, nil, nil)
	bare := srv.InitBare(t, "app.git", "0")

	dir := filepath.Join(t.TempDir(), "work")
	gittest.Run(t, "init", "--quiet", "-b", "main", dir)
	gittest.Run(t, "-C", dir, "remote", "add", "origin", srv.URL+"/app.git")
	gittest.CommitBlob(t, dir, "a", commitSize)

	require.NoError(t, NewCLIGitProvider(Config{}).Push(context.Background(), dir))
	assert.Equal(t, gittest.Refs(t, dir), gittest.Refs(t, bare))

	requests := srv.Requests("/app.git")
	require.NotEmpty(t, requests)

	for _, r := range requests {
		assert.Equal(t, "HTTP/1.1", r.Proto, r.Path)
	}
}

type pushRecorder struct {
	Git
	pushes [][]string
	// fail returns the error of push number n, counted from 1. Nil: the push runs.
	fail func(n int) error
}

func (r *pushRecorder) Push(ctx context.Context, directory string, refspecs ...string) error {
	r.pushes = append(r.pushes, refspecs)

	if r.fail != nil {
		if err := r.fail(len(r.pushes)); err != nil {
			return err
		}
	}

	return r.Git.Push(ctx, directory, refspecs...)
}

// aaa-side sorts before trunk, the default branch.
func newSource(t *testing.T) (dir, bare string) {
	t.Helper()
	requireBinary(t, "git")

	root := t.TempDir()
	dir, bare = filepath.Join(root, "work"), filepath.Join(root, "remote.git")

	gittest.Run(t, "init", "--quiet", "--bare", "-b", "trunk", bare)
	gittest.Run(t, "init", "--quiet", "-b", "trunk", dir)
	gittest.Run(t, "-C", dir, "remote", "add", "origin", "file://"+bare)

	for _, name := range []string{"c1", "c2", "c3", "c4", "c5", "c6"} {
		gittest.CommitBlob(t, dir, name, commitSize)
	}

	gittest.Run(t, "-C", dir, "tag", "-a", "-m", "v1", "v1", "trunk~2")

	for _, branch := range []string{"aaa-side", "feature-1", "feature-2", "feature-3", "gone"} {
		gittest.Run(t, "-C", dir, "switch", "--quiet", "-c", branch, "trunk")
		gittest.CommitBlob(t, dir, branch, commitSize)
	}

	gittest.Run(t, "-C", dir, "tag", "loose", "gone")
	gittest.Run(t, "-C", dir, "switch", "--quiet", "trunk")
	gittest.Run(t, "-C", dir, "branch", "--quiet", "-D", "gone")

	return dir, bare
}

func newTestPusher(git Git, maxBytes int64) *BatchPusher {
	b := NewBatchPusher(git, maxBytes)
	b.retryDelay = 0

	return b
}

func pushAll(ctx context.Context, git Git, maxBytes int64, dir string) error {
	_, err := newTestPusher(git, maxBytes).Push(ctx, dir, "trunk")

	return err
}

func TestBatchPusher_Push_UnderLimitIsOnePush(t *testing.T) {
	t.Parallel()

	dir, bare := newSource(t)
	git := &pushRecorder{Git: NewCLIGitProvider(Config{})}

	remoteAhead, err := newTestPusher(git, 100*commitSize).Push(context.Background(), dir, "trunk")
	require.NoError(t, err)
	assert.False(t, remoteAhead)

	assert.Equal(t, [][]string{{RefSpecPushAllBranches, RefSpecPushAllTags}}, git.pushes)
	assert.Equal(t, gittest.Refs(t, dir), gittest.Refs(t, bare))
}

func TestBatchPusher_Push_OverLimitPushesDefaultBranchThenBranchesThenTags(t *testing.T) {
	t.Parallel()

	dir, bare := newSource(t)
	git := &pushRecorder{Git: NewCLIGitProvider(Config{})}

	// The remote enforces the limit, with a margin for the pack header and the reused deltas.
	gittest.Run(t, "-C", bare, "config", "receive.maxInputSize", "260000")

	require.NoError(t, pushAll(context.Background(), git, 2.5*commitSize, dir))

	hash := func(rev string) string { return gittest.Run(t, "-C", dir, "rev-parse", rev) }

	assert.Equal(t, [][]string{
		{hash("trunk~4") + ":refs/heads/trunk"},
		{hash("trunk~2") + ":refs/heads/trunk"},
		{hash("trunk") + ":refs/heads/trunk"},
		{hash("aaa-side") + ":refs/heads/aaa-side", hash("feature-1") + ":refs/heads/feature-1"},
		{hash("feature-2") + ":refs/heads/feature-2", hash("feature-3") + ":refs/heads/feature-3"},
		{RefSpecPushAllBranches, RefSpecPushAllTags},
	}, git.pushes)
	assert.Equal(t, gittest.Refs(t, dir), gittest.Refs(t, bare))
}

func TestBatchPusher_Push_RemoteLimitBelowOwnLimit(t *testing.T) {
	t.Parallel()

	dir, bare := newSource(t)
	git := &pushRecorder{Git: NewCLIGitProvider(Config{})}

	gittest.Run(t, "-C", bare, "config", "receive.maxInputSize", "260000")

	require.NoError(t, pushAll(context.Background(), git, 100*commitSize, dir))

	assert.Equal(t, []string{RefSpecPushAllBranches, RefSpecPushAllTags}, git.pushes[0])
	assert.Greater(t, len(git.pushes), 3)
	assert.Equal(t, gittest.Refs(t, dir), gittest.Refs(t, bare))
}

func TestBatchPusher_Push_CommitOverRemoteLimit(t *testing.T) {
	t.Parallel()

	dir, bare := newSource(t)
	git := &pushRecorder{Git: NewCLIGitProvider(Config{})}

	gittest.Run(t, "-C", bare, "config", "receive.maxInputSize", "50000")

	err := pushAll(context.Background(), git, 100*commitSize, dir)
	require.ErrorIs(t, err, ErrPackTooLarge)
	assert.Empty(t, gittest.Refs(t, bare))
	assert.Less(t, len(git.pushes), 10)
}

func TestBatchPusher_Push_RetriesTheSameBatch(t *testing.T) {
	t.Parallel()

	dir, bare := newSource(t)
	git := &pushRecorder{Git: NewCLIGitProvider(Config{}), fail: func(n int) error {
		if n == 2 || n == 3 {
			return errors.New("HTTP 401")
		}

		return nil
	}}

	require.NoError(t, pushAll(context.Background(), git, 2.5*commitSize, dir))

	assert.Equal(t, git.pushes[1], git.pushes[2])
	assert.Equal(t, git.pushes[1], git.pushes[3])
	assert.NotEqual(t, git.pushes[3], git.pushes[4])
	assert.Equal(t, gittest.Refs(t, dir), gittest.Refs(t, bare))
}

func TestBatchPusher_Push_NextCallAdoptsPushedBatches(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dir, bare := newSource(t)
	broken := errors.New("connection reset")
	git := &pushRecorder{Git: NewCLIGitProvider(Config{}), fail: func(n int) error {
		if n > 2 {
			return broken
		}

		return nil
	}}

	require.ErrorIs(t, pushAll(ctx, git, 2.5*commitSize, dir), broken)
	assert.Len(t, git.pushes, 2+3, "two batches land, the third is tried three times")

	landed := gittest.Run(t, "-C", bare, "rev-parse", "trunk")
	assert.Equal(t, gittest.Run(t, "-C", dir, "rev-parse", "trunk~2"), landed)

	next := &pushRecorder{Git: NewCLIGitProvider(Config{})}

	require.NoError(t, pushAll(ctx, next, 2.5*commitSize, dir))
	assert.Equal(t, git.pushes[2], next.pushes[0], "the next call starts with the batch that failed")
	assert.Equal(t, gittest.Refs(t, dir), gittest.Refs(t, bare))

	next.pushes = nil

	require.NoError(t, pushAll(ctx, next, 2.5*commitSize, dir))
	assert.Empty(t, next.pushes, "nothing is left to push")
}

func TestBatchPusher_Push_RejectedReferenceIsNotRetried(t *testing.T) {
	t.Parallel()

	dir, bare := newSource(t)
	git := &pushRecorder{Git: NewCLIGitProvider(Config{})}

	foreign := filepath.Join(t.TempDir(), "foreign")
	gittest.Run(t, "init", "--quiet", "-b", "trunk", foreign)
	gittest.CommitBlob(t, foreign, "foreign", commitSize)
	gittest.Run(t, "-C", bare, "fetch", "--quiet", foreign, "trunk:trunk")

	before := gittest.Refs(t, bare)

	err := pushAll(context.Background(), git, 100*commitSize, dir)
	require.ErrorIs(t, err, ErrReferenceRejected)
	assert.Len(t, git.pushes, 1)
	assert.Equal(t, before, gittest.Refs(t, bare))
}

func TestBatchPusher_Push_CancelStopsRetries(t *testing.T) {
	t.Parallel()

	dir, _ := newSource(t)
	ctx, cancel := context.WithCancel(context.Background())
	git := &pushRecorder{Git: NewCLIGitProvider(Config{}), fail: func(int) error {
		time.AfterFunc(50*time.Millisecond, cancel)

		return errors.New("connection reset")
	}}

	pusher := NewBatchPusher(git, 100*commitSize)
	pusher.retryDelay = time.Hour

	_, err := pusher.Push(ctx, dir, "trunk")
	require.ErrorIs(t, err, context.Canceled)
	assert.Len(t, git.pushes, 1)
}

// No branch or tag points into the merged history.
func newMergeSource(t *testing.T) (dir, bare string) {
	t.Helper()
	requireBinary(t, "git")

	root := t.TempDir()
	dir, bare = filepath.Join(root, "work"), filepath.Join(root, "remote.git")

	gittest.Run(t, "init", "--quiet", "--bare", "-b", "trunk", bare)
	gittest.Run(t, "init", "--quiet", "-b", "trunk", dir)
	gittest.Run(t, "-C", dir, "remote", "add", "origin", "file://"+bare)
	gittest.CommitBlob(t, dir, "base", commitSize)

	for _, branch := range []string{"side", "old"} {
		gittest.Run(t, "-C", dir, "switch", "--quiet", "-c", branch, "trunk")

		for _, name := range []string{"1", "2", "3", "4", "5", "6"} {
			gittest.CommitBlob(t, dir, branch+name, commitSize)
		}
	}

	gittest.Run(t, "-C", dir, "switch", "--quiet", "trunk")
	gittest.Run(t, "-C", dir, "merge", "--quiet", "--no-ff", "-m", "merge", "side")
	gittest.Run(t, "-C", dir, "tag", "-a", "-m", "old", "old-release", "old")
	gittest.Run(t, "-C", dir, "branch", "--quiet", "-D", "side", "old")
	// A branch of the source under the temporary prefix is kept.
	gittest.Run(t, "-C", dir, "branch", temporaryBranchPrefix+"own", "trunk")

	return dir, bare
}

func TestBatchPusher_Push_SplitsMergedHistoryAndTagHistory(t *testing.T) {
	t.Parallel()

	dir, bare := newMergeSource(t)
	git := &pushRecorder{Git: NewCLIGitProvider(Config{})}

	gittest.Run(t, "-C", bare, "config", "receive.maxInputSize", "260000")

	require.NoError(t, pushAll(context.Background(), git, 2.5*commitSize, dir))

	assert.Equal(t,
		[]string{gittest.Run(t, "-C", dir, "rev-parse", "trunk~1") + ":refs/heads/trunk"}, git.pushes[0],
		"the default branch is the first branch on the remote")
	assert.Equal(t, gittest.Refs(t, dir), gittest.Refs(t, bare), "no temporary branch is left")
}

func TestBatchPusher_Push_TagOfBlobOverLimit(t *testing.T) {
	t.Parallel()

	requireBinary(t, "git")

	root := t.TempDir()
	dir, bare := filepath.Join(root, "work"), filepath.Join(root, "remote.git")
	git := &pushRecorder{Git: NewCLIGitProvider(Config{})}

	gittest.Run(t, "init", "--quiet", "--bare", "-b", "trunk", bare)
	gittest.Run(t, "init", "--quiet", "-b", "trunk", dir)
	gittest.Run(t, "-C", dir, "remote", "add", "origin", "file://"+bare)
	gittest.CommitBlob(t, dir, "base", 100)
	gittest.CommitBlob(t, dir, "big", commitSize)
	gittest.Run(t, "-C", dir, "tag", "-a", "-m", "blob", "blob", "trunk:big")
	gittest.Run(t, "-C", dir, "reset", "--quiet", "--hard", "trunk~1")

	require.NoError(t, pushAll(context.Background(), git, commitSize/2, dir))
	assert.Contains(t, git.pushes, []string{gittest.Run(t, "-C", dir, "rev-parse", "blob") + ":refs/tags/blob"})
	assert.Equal(t, gittest.Refs(t, dir), gittest.Refs(t, bare))
}

func TestBatchPusher_Push_NextCallRemovesTemporaryBranches(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dir, bare := newMergeSource(t)
	broken := errors.New("connection reset")
	git := &pushRecorder{Git: NewCLIGitProvider(Config{}), fail: func(n int) error {
		if n > 2 {
			return broken
		}

		return nil
	}}

	require.ErrorIs(t, pushAll(ctx, git, 2.5*commitSize, dir), broken)
	require.Regexp(t, "refs/heads/"+temporaryBranchPrefix+"[0-9a-f]{40}", gittest.Refs(t, bare))

	require.NoError(t, pushAll(ctx, NewCLIGitProvider(Config{}), 2.5*commitSize, dir))
	assert.Equal(t, gittest.Refs(t, dir), gittest.Refs(t, bare))
}

func TestBatchPusher_Push_RefusedDeleteOfTemporaryBranchesIsSuccess(t *testing.T) {
	t.Parallel()

	dir, bare := newMergeSource(t)

	gittest.Run(t, "-C", bare, "config", "receive.denyDeletes", "true")

	require.NoError(t, pushAll(context.Background(), NewCLIGitProvider(Config{}), 2.5*commitSize, dir))

	pushed := gittest.Refs(t, bare)
	assert.Regexp(t, "refs/heads/"+temporaryBranchPrefix+"[0-9a-f]{40}", pushed, "the remote keeps the temporary branches")

	for ref := range strings.Lines(gittest.Refs(t, dir)) {
		assert.Contains(t, pushed, strings.TrimSpace(ref))
	}
}

func TestBatchPusher_Push_BrokenDeleteOfTemporaryBranchesFails(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dir, bare := newMergeSource(t)
	broken := errors.New("connection reset")
	git := &pushRecorder{Git: NewCLIGitProvider(Config{})}
	git.fail = func(n int) error {
		if strings.HasPrefix(git.pushes[n-1][0], ":") {
			return broken
		}

		return nil
	}

	require.ErrorIs(t, pushAll(ctx, git, 2.5*commitSize, dir), broken)

	require.NoError(t, pushAll(ctx, NewCLIGitProvider(Config{}), 2.5*commitSize, dir))
	assert.Equal(t, gittest.Refs(t, dir), gittest.Refs(t, bare), "the next call deletes them")
}

func TestBatchPusher_Push_RemoteBranchMovedForwardIsPushed(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		maxBytes int64
	}{
		{name: "rest under the limit", maxBytes: 100 * commitSize},
		{name: "rest over the limit", maxBytes: 1.5 * commitSize},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir, bare := newSource(t)
			git := &pushRecorder{Git: NewCLIGitProvider(Config{})}

			developer := filepath.Join(t.TempDir(), "developer")
			gittest.Run(t, "-C", dir, "push", "--quiet", "origin", "trunk")
			gittest.Run(t, "clone", "--quiet", bare, developer)
			gittest.CommitBlob(t, developer, "new", commitSize)
			gittest.Run(t, "-C", developer, "push", "--quiet", "origin", "trunk")

			moved := gittest.Run(t, "-C", developer, "rev-parse", "trunk")
			local := gittest.Run(t, "-C", dir, "rev-parse", "trunk")
			want := strings.Replace(gittest.Refs(t, dir), local+" refs/heads/trunk", moved+" refs/heads/trunk", 1)

			remoteAhead, err := newTestPusher(git, tt.maxBytes).Push(context.Background(), dir, "trunk")
			require.NoError(t, err)
			assert.True(t, remoteAhead)
			assert.Equal(t, want, gittest.Refs(t, bare))

			git.pushes = nil

			remoteAhead, err = newTestPusher(git, tt.maxBytes).Push(context.Background(), dir, "trunk")
			require.NoError(t, err)
			assert.True(t, remoteAhead)
			assert.Empty(t, git.pushes, "nothing is left to push")
		})
	}
}
