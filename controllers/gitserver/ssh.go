package gitserver

import (
	"fmt"

	"github.com/go-logr/logr"
	"golang.org/x/crypto/ssh"

	"github.com/epam/edp-codebase-operator/v2/pkg/gitaccess"
	"github.com/epam/edp-codebase-operator/v2/pkg/sshhostkey"
	"github.com/epam/edp-codebase-operator/v2/pkg/util"
)

type sshClient struct {
	Config *ssh.ClientConfig
	Host   string
	Port   int32
}

func (s *sshClient) NewSession() (*ssh.Session, *ssh.Client, error) {
	hostPort := sshhostkey.HostPort(s.Host, int(s.Port))

	connection, err := ssh.Dial("tcp", hostPort, s.Config)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to dial: %w", sshhostkey.Enrich(err, hostPort))
	}

	session, err := connection.NewSession()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create session: %w", err)
	}

	return session, connection, nil
}

// checkGitServerConnection checks connection to Git server. If connection is not established, returns error.
func checkGitServerConnection(data gitaccess.SSH, log logr.Logger) error {
	log.Info("Start executing IsGitServerAccessible method to check connection to server", "host", data.Host)

	client, err := sshInitFromSecret(data, log)
	if err != nil {
		return fmt.Errorf("failed to initialize ssh client: %w", err)
	}

	var (
		s *ssh.Session
		c *ssh.Client
	)

	// NewSession already enriches host key failures; enriching again here would
	// repeat the whole remediation sentence inside GitServer .status.error.
	if s, c, err = client.NewSession(); err != nil {
		return fmt.Errorf("failed to create ssh session: %w", err)
	}

	defer util.CloseWithLogOnErr(log, c, "failed to close ssh client connection")

	if s != nil {
		defer util.CloseWithLogOnErr(log, s, "failed to close ssh client session")
	}

	return nil
}

func sshInitFromSecret(data gitaccess.SSH, logger logr.Logger) (*sshClient, error) {
	sshAuth, err := publicKey(data.Key)
	if err != nil {
		return nil, err
	}

	hostKeyCallback, hostKeyAlgorithms, err := sshhostkey.ClientConfig(data.Host, data.Port)
	if err != nil {
		return nil, err
	}

	sshConfig := &ssh.ClientConfig{
		User: data.User,
		Auth: []ssh.AuthMethod{
			sshAuth,
		},
		HostKeyCallback:   hostKeyCallback,
		HostKeyAlgorithms: hostKeyAlgorithms,
	}

	cl := &sshClient{
		Config: sshConfig,
		Host:   data.Host,
		Port:   data.Port,
	}

	logger.Info("SSH Client has been initialized", "host", data.Host, "port", data.Port)

	return cl, nil
}

func publicKey(key string) (ssh.AuthMethod, error) {
	signer, err := ssh.ParsePrivateKey([]byte(key))
	if err != nil {
		return nil, fmt.Errorf("failed to parse private key: %w", err)
	}

	return ssh.PublicKeys(signer), nil
}
