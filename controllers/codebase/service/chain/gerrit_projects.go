package chain

import (
	"context"

	ctrl "sigs.k8s.io/controller-runtime"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	"github.com/epam/edp-codebase-operator/v2/pkg/gerrit"
	"github.com/epam/edp-codebase-operator/v2/pkg/gitaccess"
)

type gerritProjects interface {
	ProjectExists(ctx context.Context, access *gitaccess.Access, project string) (bool, error)
	CreateProject(ctx context.Context, access *gitaccess.Access, project string) error
	SetHead(ctx context.Context, access *gitaccess.Access, project, branch string) error
}

func (h *PutProject) gerritProjects(access *gitaccess.Access) gerritProjects {
	if access.Mode() == codebaseApi.GitServerModeHTTPS {
		return h.gerritREST
	}

	return sshGerritProjects{client: h.gerritClient}
}

// For a legacy GitServer.
type sshGerritProjects struct {
	client gerrit.Client
}

func (p sshGerritProjects) ProjectExists(ctx context.Context, access *gitaccess.Access, project string) (bool, error) {
	creds, err := access.Credentials(ctx)
	if err != nil {
		return false, err
	}

	ssh := creds.SSH

	return p.client.CheckProjectExist(ssh.Port, ssh.Key, ssh.Host, ssh.User, project, ctrl.LoggerFrom(ctx))
}

func (p sshGerritProjects) CreateProject(ctx context.Context, access *gitaccess.Access, project string) error {
	creds, err := access.Credentials(ctx)
	if err != nil {
		return err
	}

	ssh := creds.SSH

	return p.client.CreateProject(ssh.Port, ssh.Key, ssh.Host, ssh.User, project, ctrl.LoggerFrom(ctx))
}

func (p sshGerritProjects) SetHead(ctx context.Context, access *gitaccess.Access, project, branch string) error {
	creds, err := access.Credentials(ctx)
	if err != nil {
		return err
	}

	ssh := creds.SSH

	return p.client.SetHeadToBranch(ssh.Port, ssh.Key, ssh.Host, ssh.User, project, branch, ctrl.LoggerFrom(ctx))
}
