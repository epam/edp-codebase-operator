# One GitServer secret format; the platform only reads it

A GitServer secret has one format for GitHub, GitLab, Bitbucket and Gerrit: `token` (the raw credential: HTTPS Git password and API token), `username` (the HTTPS Git user) and `secretString` (webhook secret). All three keys are required. A missing or empty required key is an error in the GitServer status. Whoever creates the secret writes every key; the operator writes nothing to the secret. The secret is Opaque, carries the label `app.edp.epam.com/secret-type: repository`, and has a free name that every consumer resolves from the GitServer. The format takes effect in one release with no fallback and no format detection: existing secrets are rewritten as part of the upgrade.

## Considered options

- Keep today's format for `nameSshKeySecret` secrets next to the new one: `token` has two meanings for Bitbucket, and every consumer branches on the field in use.
- The operator generates `secretString` when the key is missing: External Secrets Operator drops the value on its next refresh while the Git host keeps it.
- A `kubernetes.io/basic-auth` secret with `password` and the `tekton.dev/git-0` annotation, for Tekton credential initialization: binds the secret to a ServiceAccount and a host instead of the GitServer, copies the token once at pod start, and stores the token twice.
- `.git-credentials` and `.gitconfig` keys: derived copies of the token.
- A default `username` per Git provider in each consumer: one table per consumer, and shell tasks cannot share it.
- The GitServer owns every secret that no controller owns: with `creationPolicy: Merge` External Secrets Operator sets no owner, and a delete of the GitServer loses the `username` and `secretString` that the user wrote by hand.
- Rename the keys (`secretString` to `webhookSecret`): touches every consumer and every existing secret for no change in behaviour.

## Consequences

- Bitbucket `token` is raw, sent as Bearer to the API; the base64 `email:token` form is removed from the operator, the edp-tekton interceptor and reporter, the Bitbucket status task and gitfusion.
- GitLab reads `username` from the secret; the hard-coded `oauth2` user is removed.
- `secretString` is set once. Rotation is not supported: the operator does not update a webhook that exists.
- The portal generates `secretString` on create and keeps it on edit.
- A GitHub install without a secret store has two writers: the user creates the secret with `username` and `secretString`, and an ExternalSecret with `creationPolicy: Merge` adds `token`.
- The operator writes nothing to the secret, also no owner reference. A delete of the GitServer keeps a secret that has no owner reference.
- The operator does not remove an owner reference that exists, also not after a switch from `nameSshKeySecret` to `secretRef` with the same secret. A delete of the GitServer then deletes the secret. Remove the owner reference by hand to keep the secret.
- A consumer reads `token` for each Git or API operation, from a mounted file or the Kubernetes API, and holds it no longer than 60 seconds before use. The `refreshInterval` of an ExternalSecret that mints an installation token is at most 30 minutes.
