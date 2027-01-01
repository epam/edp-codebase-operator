# GitServer is HTTPS-only; `secretRef` names its secret

A GitServer declares no auth or protocol field. Every Git operation in every component uses HTTPS: a GitHub App for GitHub, a token for Gerrit, GitLab and Bitbucket. `secretRef` is the only field that names the secret, and `url` is the only field that gives the address. The CRD schema requires both. A GitServer without `url` or `secretRef` fails with an error in its status that gives the correction. `connected` is the result of one authenticated API call. Consumers that build URLs (edp-cd-pipeline-operator, edp-tekton, portal) build HTTPS URLs only.

## Considered options

- Explicit `auth.type` (`token | githubApp`) or `protocol` field: only gitfusion discovery would read it, and GitHub's target is the App alone.
- Infer the mode from secret keys (`id_rsa` present), for every GitServer or only for `nameSshKeySecret`: a GitServer's mode could flip silently when ESO rewrites its secret, and every consumer would need to read the secret.
- Cut over every provider to HTTPS in one release: selected for 3.18. A provider without an App uses a token.
- Keep `gitHost`, `httpsPort`, `sshPort`, `gitUser` and `nameSshKeySecret` in the 3.18 schema with no reader, and `url` and `secretRef` optional: `helm rollback` to 3.17 needs no CRD step, but the API server accepts a GitServer that cannot work.
- Keep SSH and a personal access token for GitHub for one more release: edp-tekton carries SSH and HTTPS GitHub triggers side by side, and gitfusion keeps two discovery paths. The App, its secret and the Argo CD credentials can be prepared before the upgrade, so the cut fails GitHub operations only from the upgrade until the GitServer is switched.

## Consequences

- The clone strategy pushes over HTTPS: size-aware batched push, `http.version=HTTP/1.1`, the token re-read before each push.
- The API server hides the fields `gitHost`, `httpsPort`, `sshPort`, `gitUser` and `nameSshKeySecret` of a stored GitServer, and the next write of the object deletes them.
- A stored GitServer without `url` and `secretRef` stays readable. A status write, a metadata patch and a delete pass. A request that changes the spec must set both fields.
- The CRD refuses the GitServer of the 3.17 chart: a rollback to 3.17 needs the 3.17 CRD first.
- gitfusion on GitHub uses the installation path only.
- External Secrets Operator is required for GitHub: it mints the installation token.
- The cut ships only after the migration and the rollback pass on a live platform.
- Least-privilege tokens per role or per repository are out of scope: a GitServer has one secret.
