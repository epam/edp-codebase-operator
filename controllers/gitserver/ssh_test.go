package gitserver

import (
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	"github.com/epam/edp-codebase-operator/v2/pkg/gitaccess"
)

func Test_sshInitFromSecret_verifiesHostKeys(t *testing.T) {
	knownHosts := filepath.Join(t.TempDir(), "ssh_known_hosts")
	require.NoError(t, os.WriteFile(knownHosts, []byte(
		"[git.example.com]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl\n",
	), 0o600))
	t.Setenv("SSH_KNOWN_HOSTS", knownHosts)

	client, err := sshInitFromSecret(gitaccess.SSH{
		Host: "git.example.com",
		User: "git",
		Key:  testKey,
		Port: 2222,
	}, logr.Discard())
	require.NoError(t, err)

	// The connection must never be established without a host key check.
	require.NotNil(t, client.Config.HostKeyCallback)
	// Algorithms must be narrowed to what is on file, otherwise a server offering
	// an unpinned key type fails as a mismatch rather than as a missing entry.
	assert.Equal(t, []string{"ssh-ed25519"}, client.Config.HostKeyAlgorithms)
}

func Test_sshInitFromSecret_failsWithoutKnownHosts(t *testing.T) {
	t.Setenv("SSH_KNOWN_HOSTS", filepath.Join(t.TempDir(), "absent"))

	client, err := sshInitFromSecret(gitaccess.SSH{
		Host: "git.example.com",
		User: "git",
		Key:  testKey,
		Port: 22,
	}, logr.Discard())

	require.Error(t, err)
	assert.Nil(t, client)
	// This message reaches the user through GitServer .status.error.
	assert.Contains(t, err.Error(), "known_hosts")
}

func Test_publicKey(t *testing.T) {
	tests := []struct {
		name    string
		key     string
		wantErr assert.ErrorAssertionFunc
	}{
		{
			name:    "success",
			key:     testKey,
			wantErr: assert.NoError,
		},
		{
			name:    "success",
			key:     "invalid-key",
			wantErr: assert.Error,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := publicKey(tt.key)
			tt.wantErr(t, err)
		})
	}
}

// startSSHServer accepts sessions of the user "git" with testKey. Its host key is the one entry in known_hosts.
func startSSHServer(t *testing.T) int32 {
	t.Helper()

	signer, err := ssh.ParsePrivateKey([]byte(testKey))
	require.NoError(t, err)

	config := &ssh.ServerConfig{
		PublicKeyCallback: func(conn ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if conn.User() != "git" || string(key.Marshal()) != string(signer.PublicKey().Marshal()) {
				return nil, assert.AnError
			}

			return nil, nil
		},
	}
	config.AddHostKey(signer)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })

	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}

			go func() {
				_, channels, requests, err := ssh.NewServerConn(conn, config)
				if err != nil {
					return
				}

				go ssh.DiscardRequests(requests)

				for channel := range channels {
					if _, sessionRequests, err := channel.Accept(); err == nil {
						go ssh.DiscardRequests(sessionRequests)
					}
				}
			}()
		}
	}()

	knownHosts := filepath.Join(t.TempDir(), "ssh_known_hosts")
	line := knownhosts.Line([]string{listener.Addr().String()}, signer.PublicKey())
	require.NoError(t, os.WriteFile(knownHosts, []byte(line+"\n"), 0o600))
	t.Setenv("SSH_KNOWN_HOSTS", knownHosts)

	return int32(listener.Addr().(*net.TCPAddr).Port)
}

func TestReconcileGitServer_Reconcile_LegacyGitServerConnectsOverSSH(t *testing.T) {
	sshPort := startSSHServer(t)

	for _, provider := range []string{codebaseApi.GitProviderGitlab, codebaseApi.GitProviderBitbucket} {
		for gitUser, wantError := range map[string]string{"git": "", "other": "unable to authenticate"} {
			t.Run(provider+" with gitUser "+gitUser, func(t *testing.T) {
				gs := sshKeyGitServer(provider)
				gs.Spec.GitHost = "127.0.0.1"
				gs.Spec.SshPort = sshPort
				gs.Spec.GitUser = gitUser
				secret := gitSecret(map[string]string{"token": "t", "secretString": "s", "id_rsa": testKey})

				got := reconcileGitServer(t, newGitServerClient(t, gs, secret), gs)

				assert.Equal(t, wantError == "", got.Status.Connected)
				assert.Equal(t, wantError == "", got.Status.IsSuccess())
				assert.Contains(t, got.Status.Error, wantError)
			})
		}
	}
}
