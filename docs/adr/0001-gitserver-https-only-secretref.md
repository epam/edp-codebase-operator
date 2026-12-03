# GitServer is HTTPS-only; the secret field selects the mode

A GitServer declares no auth or protocol field. The target is HTTPS for every Git operation in every component: a GitHub App for GitHub, a token for GitLab and Bitbucket. The new field `secretRef` replaces `nameSshKeySecret`. Exactly one of the two is set. A GitServer with `secretRef` uses HTTPS only and ignores `id_rsa`. A GitServer with `nameSshKeySecret` is a legacy GitServer and keeps today's SSH-when-`id_rsa` behaviour until SSH support, `gitUser` and `sshPort` are removed. Consumers that build URLs (edp-cd-pipeline-operator, edp-tekton, portal) choose by which field is set and never read the secret to decide.

## Considered options

- Explicit `auth.type` (`token | githubApp`) or `protocol` field: only gitfusion discovery would read it, and GitHub's target is the App alone.
- Infer the mode from secret keys (`id_rsa` present): a GitServer's mode could flip silently when ESO rewrites its secret, and every consumer would need to read the secret.
- Cut over to HTTPS in one release: breaks existing SSH GitServers during the migration.

## Consequences

- The clone strategy pushes over HTTPS: size-aware batched push, `http.version=HTTP/1.1`, the token re-read before each push.
- gitfusion on GitHub uses the installation path only. A GitHub PAT GitServer loses owner and repository discovery.
- Least-privilege tokens per role or per repository are out of scope: a GitServer has one secret.
