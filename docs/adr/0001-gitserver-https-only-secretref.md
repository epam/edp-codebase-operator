# GitServer is HTTPS-only; the secret field selects the mode

A GitServer declares no auth or protocol field. The target is HTTPS for every Git operation in every component: a GitHub App for GitHub, a token for Gerrit, GitLab and Bitbucket. The new field `secretRef` replaces `nameSshKeySecret`. The CRD accepts both, one or neither: `secretRef` wins, and a GitServer with neither fails with an error in its status. A GitServer with `secretRef` uses HTTPS only and ignores `id_rsa`. GitHub cuts over in the release that adds `secretRef`: a GitHub GitServer needs `secretRef` and a GitHub App, and without `secretRef` it fails with an error in its status. A Gerrit GitServer needs `secretRef`, and without `secretRef` it fails with an error in its status. A GitLab or Bitbucket GitServer with `nameSshKeySecret` and no `secretRef` is a legacy GitServer: it always uses SSH and its secret holds `id_rsa`, until SSH support, `gitUser` and `sshPort` are removed. A GitLab or Bitbucket GitServer that runs over HTTPS uses `secretRef`. Consumers that build URLs (edp-cd-pipeline-operator, edp-tekton, portal) choose by whether `secretRef` is set and never read the secret to decide.

## Considered options

- Explicit `auth.type` (`token | githubApp`) or `protocol` field: only gitfusion discovery would read it, and GitHub's target is the App alone.
- Infer the mode from secret keys (`id_rsa` present), for every GitServer or only for `nameSshKeySecret`: a GitServer's mode could flip silently when ESO rewrites its secret, and every consumer would need to read the secret.
- Cut over every provider to HTTPS in one release: breaks GitServers whose provider has no App to migrate to.
- Keep SSH and a personal access token for GitHub for one more release: edp-tekton carries SSH and HTTPS GitHub triggers side by side, and gitfusion keeps two discovery paths. The App, its secret and the Argo CD credentials can be prepared before the upgrade, so the cut fails GitHub operations only from the upgrade until the GitServer is switched.

## Consequences

- The clone strategy pushes over HTTPS: size-aware batched push, `http.version=HTTP/1.1`, the token re-read before each push.
- The SSH fields `sshPort`, `gitUser` and `nameSshKeySecret` are optional in the CRD. A GitServer with `secretRef` needs none of them, and no consumer reads them for it.
- gitfusion on GitHub uses the installation path only.
- External Secrets Operator is required for GitHub: it mints the installation token.
- The cut ships only after the migration and the rollback pass on a live platform.
- Least-privilege tokens per role or per repository are out of scope: a GitServer has one secret.
