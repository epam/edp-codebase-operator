# Codebase operator

The operator provisions and tracks the source-code side of KubeRocketCI: Git repositories, their branches, the Git servers they live on, the images built from them, and the auto-deploys those images trigger. Its CRDs are the source of truth that edp-cd-pipeline-operator, edp-tekton, the portal and the CLI read.

## Source code

**Codebase**:
A Git repository the platform builds and deploys, with its language, framework, build tool, versioning and GitServer.
_Avoid_: project, repo (for the resource), component

**Codebase type**:
What a codebase is for, e.g. `application`, `library`, `autotest`. The GitOps codebase is the one `system` codebase that holds environment values.
_Avoid_: kind, category

**Strategy**:
How a codebase's repository comes in: `create` (the operator creates a new repository, empty or from a template), `clone` (the operator copies an outside repository into a new one on the GitServer), `import` (an existing repository on the GitServer is used as is).
_Avoid_: integration strategy, onboarding mode

**Git URL path**:
The repository's path on its GitServer, starting with `/`, e.g. `/company/api-app`. Without the leading slash it is the project ID.
_Avoid_: repo URL, project path

**Clone credentials**:
A username and password Secret used once to read the outside repository of a `clone` codebase; deleted after use by default.
_Avoid_: GitServer secret (for this Secret)

**Versioning**:
How a codebase's builds are numbered: `default` (no version) or `semver` (version set per branch, starting from `startFrom`). `edp` is a deprecated alias of `semver`.
_Avoid_: version type, release scheme

**CodebaseBranch**:
A branch of a codebase that the platform runs pipelines for, with its version, release flag and pipelines map.
_Avoid_: branch (for the resource)

**Default branch**:
The branch a codebase starts with and builds from by default; the operator creates its CodebaseBranch.
_Avoid_: main branch, master (as a concept)

**Pipelines map**:
The Tekton pipeline names a CodebaseBranch runs, keyed by purpose: `review`, `build`, `security`.
_Avoid_: pipeline config, triggers

**Stale branch**:
A CodebaseBranch whose branch no longer exists in the repository; its `Stale` condition is `True`.
_Avoid_: deleted branch, orphan branch

## Git servers

**GitServer**:
One Git host the platform talks to: Git provider, host, SSH and HTTPS ports, Git user, and the GitServer secret.
_Avoid_: VCS, SCM, Git provider (for the resource)

**Git provider**:
The kind of Git host: `gerrit`, `github`, `gitlab` or `bitbucket`. It selects the API adapter.
_Avoid_: VCS type, platform

**GitServer secret**:
The one Secret a GitServer authenticates with. It holds `token` (the raw credential: HTTPS Git password and API token), `username` (the HTTPS Git user), `secretString` (webhook secret) and, on a legacy GitServer, `id_rsa` (SSH key). Each key means the same for GitHub, GitLab, Bitbucket and Gerrit; the secret of a legacy Gerrit GitServer is outside this format. Whoever creates the Secret writes it; the platform only reads it.
_Avoid_: SSH key secret, credentials secret

**Legacy GitServer**:
A Gerrit, GitLab or Bitbucket GitServer that names its secret with `nameSshKeySecret`. It always uses SSH for Git, with the user from `gitUser`. GitHub has no legacy GitServer: it connects through a GitHub App only.
_Avoid_: SSH GitServer, old GitServer

**Webhook**:
The per-repository hook the operator registers on the Git host so push and pull request events reach the codebase's EventListener; it is signed with `secretString`.
_Avoid_: hook (alone), trigger

**GitHub App**:
A GitHub identity installed on an organization or account that a GitHub GitServer authenticates as, in place of a personal token and SSH key. It acts as `<app>[bot]`. The only auth for GitHub GitServers.
_Avoid_: bot user, OAuth app, service account

**Installation token**:
A token one GitHub App installation issues, valid for one hour, scoped to the installation's repositories and permissions. The platform's Git, API and webhook calls on an App GitServer use it.
_Avoid_: PAT, access token (alone)

## Images and deploy

**CodebaseImageStream**:
The container image of one codebase branch (registry path without tag) and the tags built for it.
_Avoid_: image stream (the OpenShift object), registry

**Tag**:
One built version of a CodebaseImageStream: name, creation time, digest.
_Avoid_: version (for the image), release

**CDStageDeploy**:
A request to deploy new tags into one stage of one CD pipeline, created when a tag arrives for a stage with auto-deploy. Status: `pending`, `in-queue`, `running`, `completed`, `failed`.
_Avoid_: deployment, deploy job

**Auto-deploy**:
A stage's trigger type that deploys on new tags without a person. `Auto`: every codebase gets its latest tag. `Auto-stable`: only the codebase with the new tag changes; the others keep the tag the stage records as deployed.
_Avoid_: CD trigger, continuous deploy

## Operator internals

**Chain**:
The ordered list of handlers one controller runs per reconcile; a handler's error stops the chain.
_Avoid_: pipeline, workflow

**Failure count**:
How many reconciles in a row failed for one object; it sets the requeue delay.
_Avoid_: retry count, attempts
