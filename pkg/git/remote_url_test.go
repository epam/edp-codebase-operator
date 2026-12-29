package v2

import (
	"context"
	"net"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCLIGitProvider_RefusesRemoteURL(t *testing.T) {
	operations := map[string]func(ctx context.Context, git *CLIGitProvider, repoURL, directory string) error{
		"Clone": func(ctx context.Context, git *CLIGitProvider, repoURL, directory string) error {
			return git.Clone(ctx, repoURL, filepath.Join(directory, "clone"))
		},
		"Checkout": func(ctx context.Context, git *CLIGitProvider, _, directory string) error {
			return git.Checkout(ctx, directory, "main", true)
		},
		"CheckoutRemoteBranch": func(ctx context.Context, git *CLIGitProvider, _, directory string) error {
			return git.CheckoutRemoteBranch(ctx, directory, "main")
		},
		"FetchObjects": func(ctx context.Context, git *CLIGitProvider, _, directory string) error {
			return git.FetchObjects(ctx, directory, "refs/heads/main")
		},
		"Push": func(ctx context.Context, git *CLIGitProvider, _, directory string) error {
			return git.Push(ctx, directory)
		},
		"CheckPermissions": func(ctx context.Context, git *CLIGitProvider, repoURL, _ string) error {
			return git.CheckPermissions(ctx, repoURL)
		},
		"ListRemoteBranches": func(ctx context.Context, git *CLIGitProvider, repoURL, _ string) error {
			_, err := git.ListRemoteBranches(ctx, repoURL)

			return err
		},
		"ResolveRemoteReference": func(ctx context.Context, git *CLIGitProvider, repoURL, _ string) error {
			_, err := git.ResolveRemoteReference(ctx, repoURL, "main")

			return err
		},
		"ListRemoteReferences": func(ctx context.Context, git *CLIGitProvider, repoURL, _ string) error {
			_, err := git.ListRemoteReferences(ctx, repoURL)

			return err
		},
		"CreateRemoteBranchViaRefUpdate": func(ctx context.Context, git *CLIGitProvider, repoURL, _ string) error {
			return git.CreateRemoteBranchViaRefUpdate(ctx, repoURL, "feature", "main")
		},
	}

	var connections atomic.Int32

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	t.Cleanup(func() { _ = listener.Close() })

	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}

			connections.Add(1)

			_ = conn.Close()
		}
	}()

	address := listener.Addr().String()

	for form, repoURL := range map[string]string{
		"ssh":             "ssh://usr:s3cret@" + address + "/o/app.git",
		"scp syntax":      "usr:s3cret@127.0.0.1:o/app.git",
		"http":            "http://usr:s3cret@" + address + "/o/app.git",
		"git":             "git://" + address + "/o/app.git",
		"uppercase https": "HTTPS://usr:s3cret@" + address + "/o/app.git",
		"remote helper":   "https::ssh://usr:s3cret@" + address + "/o/app.git",
	} {
		directory := newRedirectWorkTree(t, repoURL)

		for name, operation := range operations {
			for credential, config := range map[string]Config{
				"token":         {Username: "bot", Token: redirectToken},
				"no credential": {},
			} {
				t.Run(name+"/"+form+"/"+credential, func(t *testing.T) {
					before := connections.Load()

					err := operation(context.Background(), NewCLIGitProvider(config), repoURL, directory)

					require.ErrorContains(t, err, "the remote URL must start with https://")
					assert.NotContains(t, err.Error(), "s3cret")
					assert.Equal(t, before, connections.Load(), "the server got a connection")
				})
			}
		}
	}
}
