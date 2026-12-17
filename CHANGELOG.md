<a name="unreleased"></a>
## [Unreleased]


<a name="v2.38.0"></a>
## v2.38.0 - 2026-12-16
### Features

- Build the template URL for the KubeRocketCI organization
- Use git CLI for clone, push, checkout and commit
- validate Codebase deletion against deployment usage and return structured errors
- label Codebases with a normalized gitUrlPath hash
- Reconcile EventListener labelSelector for declarative trigger registration
- Add stale branch detection and cleanup for codebase branches
- add HTTPRoute exposure to application Helm chart scaffold
- add Envoy Gateway HTTPRoute support for GitServer webhook
- replace self-signed cert generation with cert-manager
- populate image digest in APPLICATIONS_PAYLOAD
- add image digest field to CodebaseImageStream CRD and Helm scaffolding
- simplify GitLab CI template selection via annotation-based ConfigMap lookup
- add tektonDisabled field and ciTool enum validation for multi-CI support
- Add Docker registry and podLabels to helm chart ([#246](https://github.com/epam/edp-codebase-operator/issues/246))
- Add validation for gitUrlPath to ensure it does not end with a space ([#236](https://github.com/epam/edp-codebase-operator/issues/236))
- Add CloneRepositoryCredentials to Codebase spec ([#234](https://github.com/epam/edp-codebase-operator/issues/234))
- Add support onboarding git projects with access token ([#231](https://github.com/epam/edp-codebase-operator/issues/231))
- Add support for gitlabci ([#225](https://github.com/epam/edp-codebase-operator/issues/225))
- Support creation git branch from another branch ([#214](https://github.com/epam/edp-codebase-operator/issues/214))
- CodebaseBranch spec improvements ([#208](https://github.com/epam/edp-codebase-operator/issues/208))
- Allow usage of any branch name for CodebaseBranch ([#198](https://github.com/epam/edp-codebase-operator/issues/198))
- Add support for private repository creation ([#181](https://github.com/epam/edp-codebase-operator/issues/181))
- Rename platform versioning from edp to semver ([#176](https://github.com/epam/edp-codebase-operator/issues/176))
- Add validation webhook for protected resources ([#176](https://github.com/epam/edp-codebase-operator/issues/176))
- Update Auto-stable deploy strategy logic ([#147](https://github.com/epam/edp-codebase-operator/issues/147))
- Add support for clone/create strategy for Bitbucket ([#143](https://github.com/epam/edp-codebase-operator/issues/143))
- Add auto-deploy type Auto-stable ([#139](https://github.com/epam/edp-codebase-operator/issues/139))
- Add support for Bitbucket webhooks ([#134](https://github.com/epam/edp-codebase-operator/issues/134))
- Add baseline support for bitbucket cloud ([#134](https://github.com/epam/edp-codebase-operator/issues/134))
- Implement fallback strategy for RPM packaging ([#123](https://github.com/epam/edp-codebase-operator/issues/123))
- Add support for RPM packages ([#116](https://github.com/epam/edp-codebase-operator/issues/116))
- Add dynamic pipelines names for CodebaseBranch ([#112](https://github.com/epam/edp-codebase-operator/issues/112))
- Add support for C/C++ languages ([#108](https://github.com/epam/edp-codebase-operator/issues/108))
- Remove deprecated v1alpha1 versions from the operator ([#101](https://github.com/epam/edp-codebase-operator/issues/101))
- Add cleanup of CodebaseImageStreams ([#97](https://github.com/epam/edp-codebase-operator/issues/97))
- Add GitServer reconciliation status ([#97](https://github.com/epam/edp-codebase-operator/issues/97))
- Skip Ingress creation if GitServer.spec.WebhookUrl is set ([#95](https://github.com/epam/edp-codebase-operator/issues/95))
- Set EventListener with edp prefix ([#83](https://github.com/epam/edp-codebase-operator/issues/83))
- Add label with GitServer name to EventListener ([#83](https://github.com/epam/edp-codebase-operator/issues/83))
- Add status for Codemie secret ([#86](https://github.com/epam/edp-codebase-operator/issues/86))
- Support GitServers with a custom name ([#83](https://github.com/epam/edp-codebase-operator/issues/83))
- Implement queue for auto-deploy in pipelines ([#71](https://github.com/epam/edp-codebase-operator/issues/71))
- Update helm-template produced by operator ([#68](https://github.com/epam/edp-codebase-operator/issues/68))
- Process integration secret status for ghrc ([#63](https://github.com/epam/edp-codebase-operator/issues/63))
- Add delay for reconciling CDStageDeploy ([#47](https://github.com/epam/edp-codebase-operator/issues/47))
- Change naming approach for CDStageDeploy CR ([#47](https://github.com/epam/edp-codebase-operator/issues/47))
- Get EventListener Ingress by GitServer name ([#45](https://github.com/epam/edp-codebase-operator/issues/45))
- Change auto-deploy flow to a new approach ([#44](https://github.com/epam/edp-codebase-operator/issues/44))
- Migrate from EDPComponent to QuickLink ([#42](https://github.com/epam/edp-codebase-operator/issues/42))
- Migrate from EDPComponent to QuickLink ([#42](https://github.com/epam/edp-codebase-operator/issues/42))
- Change EDP icon for Jira weblinks ([#41](https://github.com/epam/edp-codebase-operator/issues/41))
- Implement a new QuickLink CRD ([#40](https://github.com/epam/edp-codebase-operator/issues/40))
- Enable secret status in annotation for argocd ([#39](https://github.com/epam/edp-codebase-operator/issues/39))
- Add webhookUrl optional property to the GitServer spec ([#37](https://github.com/epam/edp-codebase-operator/issues/37))
- Use event-listener name for Ingress and Route ([#36](https://github.com/epam/edp-codebase-operator/issues/36))
- Send telemetry metrics to the EDP backend ([#31](https://github.com/epam/edp-codebase-operator/issues/31))
- Add connection status to registry integration secret ([#29](https://github.com/epam/edp-codebase-operator/issues/29))
- Add connection error to integration secret ([#29](https://github.com/epam/edp-codebase-operator/issues/29))
- Add connection status to the integration secret annotation ([#29](https://github.com/epam/edp-codebase-operator/issues/29))
- Automate rekor uuid in release tag ([#27](https://github.com/epam/edp-codebase-operator/issues/27))
- Clean private repository secret ([#25](https://github.com/epam/edp-codebase-operator/issues/25))
- Migrate registry url from EDP component to edp-config configmap ([#20](https://github.com/epam/edp-codebase-operator/issues/20))
- Allow CodebaseImageStream to contain docker hub image ([#17](https://github.com/epam/edp-codebase-operator/issues/17))
- Add valid error in status field of GitServer ([#15](https://github.com/epam/edp-codebase-operator/issues/15))

### Bug Fixes

- Retry signature and Rekor lookups in the release workflow
- Build the image on Alpine 3.24
- Bump golang.org/x/net to v0.62.0
- Use ssh.bitbucket.org for Bitbucket Cloud SSH connections
- Cap git pack memory, push atomically, pin apk minors
- Count terminating CDPipelines as usage in the deletion webhooks
- Reduce the operator's RBAC to the permissions it uses
- Verify TLS certificates in integration secret connection checks
- Verify SSH host keys for all git, GitServer and Gerrit connections
- Make create-strategy provisioning idempotent and refuse destructive pushes
- Check the fetched ref namespace and force-fetch in remote checkout
- Remove stray init master branch before pushing operator-authored repositories
- Replace clone-based CodebaseBranch git operations with packless transport
- align scaffolded helm chart README with helm-docs
- Enable leader election in the operator deployment
- default gatewayApi values to prevent nil-pointer render
- garbage-collect GitServer credentials Secret on deletion
- add image.digest to Helm scaffolding README templates
- add Helm chart validation to CI pipeline and fix label indentation
- update CodebaseBranch pipelines example with security field ([#254](https://github.com/epam/edp-codebase-operator/issues/254))
- Raise pod memory to prevent clone OOM ([#240](https://github.com/epam/edp-codebase-operator/issues/240))
- Branch repository provisioning with gitprovider v2 ([#231](https://github.com/epam/edp-codebase-operator/issues/231))
- CodebaseImageStream labels break auto-deploy ([#198](https://github.com/epam/edp-codebase-operator/issues/198))
- Prevent cleaning build number for CodebaseBranch ([#194](https://github.com/epam/edp-codebase-operator/issues/194))
- Missing namespace selector for codebaseimagestream webhook ([#176](https://github.com/epam/edp-codebase-operator/issues/176))
- Processing default branch for bitbucket ([#155](https://github.com/epam/edp-codebase-operator/issues/155))
- Ignore extra labels in CodebaseImageStream for auto-deploy ([#153](https://github.com/epam/edp-codebase-operator/issues/153))
- CDStageDeploy stuck in the running status ([#131](https://github.com/epam/edp-codebase-operator/issues/131))
- Align label for gen-ai chat secret ([#86](https://github.com/epam/edp-codebase-operator/issues/86))
- Integration secret shows connected status for invalid credentials ([#105](https://github.com/epam/edp-codebase-operator/issues/105))
- Integration secret shows connected status for invalid credentials ([#105](https://github.com/epam/edp-codebase-operator/issues/105))
- 401 error for correct username and password in JiraServer ([#103](https://github.com/epam/edp-codebase-operator/issues/103))
- Fix service name for the ingress ([#83](https://github.com/epam/edp-codebase-operator/issues/83))
- Update EventListener name to include edp prefix ([#83](https://github.com/epam/edp-codebase-operator/issues/83))
- Ensure ingress has proper labeling ([#83](https://github.com/epam/edp-codebase-operator/issues/83))
- Deploy pipeline is failed if deploy with ingress ([#80](https://github.com/epam/edp-codebase-operator/issues/80))
- Incorrect handling of parallel CDStageDeploy ([#71](https://github.com/epam/edp-codebase-operator/issues/71))
- Set default pending status for CDStageDeploy ([#71](https://github.com/epam/edp-codebase-operator/issues/71))
- Align helm-docs to the latest changes ([#68](https://github.com/epam/edp-codebase-operator/issues/68))
- Fix helm-docs for new helm-chart ([#68](https://github.com/epam/edp-codebase-operator/issues/68))
- Align helm chart to more generalized configuration ([#68](https://github.com/epam/edp-codebase-operator/issues/68))
- Set CodebaseBranch failed status ([#65](https://github.com/epam/edp-codebase-operator/issues/65))
- Enable failed status for CodebaseBranch ([#65](https://github.com/epam/edp-codebase-operator/issues/65))
- Failed auto-deploy for the release branch ([#52](https://github.com/epam/edp-codebase-operator/issues/52))
- Fails to reprocess Codebase in case error ([#46](https://github.com/epam/edp-codebase-operator/issues/46))
- Do not fail reconciliation when CDStageDeploy exists ([#47](https://github.com/epam/edp-codebase-operator/issues/47))
- Auto-deploy failed into a remote cluster ([#49](https://github.com/epam/edp-codebase-operator/issues/49))
- Connection status for docker repository is failed ([#48](https://github.com/epam/edp-codebase-operator/issues/48))
- Empty auto-deploy flow logs attributes ([#44](https://github.com/epam/edp-codebase-operator/issues/44))
- Set success status for JiraServer ([#42](https://github.com/epam/edp-codebase-operator/issues/42))
- Empty project failed status ([#43](https://github.com/epam/edp-codebase-operator/issues/43))
- Fix deployment template for telemetry ([#31](https://github.com/epam/edp-codebase-operator/issues/31))
- Use minutes for telemetry delay ([#31](https://github.com/epam/edp-codebase-operator/issues/31))
- Integration status for dockerhub registry failed ([#29](https://github.com/epam/edp-codebase-operator/issues/29))
- Use EDP approach for label naming ([#29](https://github.com/epam/edp-codebase-operator/issues/29))
- Reset version for edp versioning in case the new release branch created is not working ([#24](https://github.com/epam/edp-codebase-operator/issues/24))
- Auto deploy failed with GitOps approach ([#23](https://github.com/epam/edp-codebase-operator/issues/23))
- Build pipeline failed for go operator sdk on sonar step ([#12](https://github.com/epam/edp-codebase-operator/issues/12))

### Code Refactoring

- Drop the codebaseName label of CodebaseBranch
- Remove dead git methods and vestigial CodebaseBranch workdir cleanup
- extract duplicated literals and hostname formatting in EventListener creation
- Project onboarding workflow ([#231](https://github.com/epam/edp-codebase-operator/issues/231))
- Extract common git repository preparation logic ([#229](https://github.com/epam/edp-codebase-operator/issues/229))
- Use Status().Patch() for git status updates in chain handlers ([#227](https://github.com/epam/edp-codebase-operator/issues/227))
- Move gitlab configuration to the separate chain handler ([#225](https://github.com/epam/edp-codebase-operator/issues/225))
- Codebase label for CodebaseBranch ([#198](https://github.com/epam/edp-codebase-operator/issues/198))
- Update codebase and codebasebranch label to improve consistency ([#198](https://github.com/epam/edp-codebase-operator/issues/198))
- Fix hard-coded EventListener name ([#83](https://github.com/epam/edp-codebase-operator/issues/83))
- Migrate EDPComponent CRD to edp-codebase-operator ([#40](https://github.com/epam/edp-codebase-operator/issues/40))
- Replace edpName with helm Release Namespace value ([#10](https://github.com/epam/edp-codebase-operator/issues/10))

### Testing

- Use Java 17 in the Jira issue metadata tests
- Add check for EventListener creation ([#83](https://github.com/epam/edp-codebase-operator/issues/83))

### Routine

- Reject the removed groovy-pipeline language
- Cache CI tools by version
- Update current development version
- Bump Go to 1.27.3
- Update current development version
- Bump Go to 1.26.9
- Update current development version
- Update current development version
- Update current development version
- bump k8s.io and other dependencies
- Update current development version
- Update commit message pattern validation and CHANGELOG
- Update current development version
- Update current development version ([#272](https://github.com/epam/edp-codebase-operator/issues/272))
- remove CodeMie integration
- bump dependencies to address vulnerabilities
- Upgrade golangci-lint from v1.64.7 to v2.8.0 ([#257](https://github.com/epam/edp-codebase-operator/issues/257))
- add security pipeline field to CodebaseBranch CRD ([#254](https://github.com/epam/edp-codebase-operator/issues/254))
- Update Operator SDK from v1.39.2 to v1.42.0 ([#252](https://github.com/epam/edp-codebase-operator/issues/252))
- Update CI pipelines ([#249](https://github.com/epam/edp-codebase-operator/issues/249))
- Update current development version ([#249](https://github.com/epam/edp-codebase-operator/issues/249))
- Update current development version ([#244](https://github.com/epam/edp-codebase-operator/issues/244))
- Update Kuberocketai to the latest stable version
- Update KubeRocketAI ([#220](https://github.com/epam/edp-codebase-operator/issues/220))
- Setup KubeRocketAI ([#220](https://github.com/epam/edp-codebase-operator/issues/220))
- Update current development version ([#217](https://github.com/epam/edp-codebase-operator/issues/217))
- Allow overriding securityContext fields ([#212](https://github.com/epam/edp-codebase-operator/issues/212))
- Add multi-architecture build support ([#210](https://github.com/epam/edp-codebase-operator/issues/210))
- Update current development version ([#196](https://github.com/epam/edp-codebase-operator/issues/196))
- Update current development version ([#192](https://github.com/epam/edp-codebase-operator/issues/192))
- Add ImagePullSecrets field support ([#190](https://github.com/epam/edp-codebase-operator/issues/190))
- Rename ConfigMap from 'edp-config' to 'krci-config' ([#183](https://github.com/epam/edp-codebase-operator/issues/183))
- Update current development version ([#187](https://github.com/epam/edp-codebase-operator/issues/187))
- Update Telemetry endpoint ([#174](https://github.com/epam/edp-codebase-operator/issues/174))
- Update current development version ([#170](https://github.com/epam/edp-codebase-operator/issues/170))
- Make QuickLink installation optional ([#168](https://github.com/epam/edp-codebase-operator/issues/168))
- Update current development version ([#166](https://github.com/epam/edp-codebase-operator/issues/166))
- Update current development version ([#158](https://github.com/epam/edp-codebase-operator/issues/158))
- Update Pull Request Template ([#21](https://github.com/epam/edp-codebase-operator/issues/21))
- Update current development version ([#150](https://github.com/epam/edp-codebase-operator/issues/150))
- Add set version block ([#145](https://github.com/epam/edp-codebase-operator/issues/145))
- Update alpine base image to v3.18.9 ([#141](https://github.com/epam/edp-codebase-operator/issues/141))
- Align argo-cd diff for OKD resources ([#76](https://github.com/epam/edp-codebase-operator/issues/76))
- Change apiVersion for OKD RBAC resources ([#76](https://github.com/epam/edp-codebase-operator/issues/76))
- Update default rpm spec and service templates ([#123](https://github.com/epam/edp-codebase-operator/issues/123))
- Add printcolumn for CDStageDeploy object ([#116](https://github.com/epam/edp-codebase-operator/issues/116))
- Do not rely on rpm changelog during build process ([#116](https://github.com/epam/edp-codebase-operator/issues/116))
- Hide rpm publish env variables ([#116](https://github.com/epam/edp-codebase-operator/issues/116))
- Allow to define binary path for RPM build ([#116](https://github.com/epam/edp-codebase-operator/issues/116))
- Deprecate codebasebranch properties ([#114](https://github.com/epam/edp-codebase-operator/issues/114))
- Set jira web-link icon to KubeRocketCI ([#108](https://github.com/epam/edp-codebase-operator/issues/108))
- Update documentation ([#108](https://github.com/epam/edp-codebase-operator/issues/108))
- Update codeql and codecov scan gh actions ([#83](https://github.com/epam/edp-codebase-operator/issues/83))
- Update current development version ([#81](https://github.com/epam/edp-codebase-operator/issues/81))
- Update argocd diff ([#76](https://github.com/epam/edp-codebase-operator/issues/76))
- Set Go 1.22 for CodeQL ([#58](https://github.com/epam/edp-codebase-operator/issues/58))
- Bump to Go 1.22 ([#58](https://github.com/epam/edp-codebase-operator/issues/58))
- Add codeowners file to the repo ([#56](https://github.com/epam/edp-codebase-operator/issues/56))
- Migrate from gerrit to github pipelines ([#54](https://github.com/epam/edp-codebase-operator/issues/54))
- Remove deprecated EDPComponents CRD ([#42](https://github.com/epam/edp-codebase-operator/issues/42))
- Update current development version ([#50](https://github.com/epam/edp-codebase-operator/issues/50))
- Bump alpine version ([#51](https://github.com/epam/edp-codebase-operator/issues/51))
- Update current development version ([#50](https://github.com/epam/edp-codebase-operator/issues/50))
- Remove Jira EDPComponent CR ([#168](https://github.com/epam/edp-codebase-operator/issues/168))
- Add jira QuickLink ([#168](https://github.com/epam/edp-codebase-operator/issues/168))
- Bump github.com/cloudflare/circl from 1.3.3 to 1.3.7 ([#38](https://github.com/epam/edp-codebase-operator/issues/38))
- Bump github.com/go-git/go-git/v5 to 5.11.0 ([#34](https://github.com/epam/edp-codebase-operator/issues/34))
- Bump golang.org/x/crypto from 0.14.0 to 0.17.0 ([#33](https://github.com/epam/edp-codebase-operator/issues/33))
- Update alpine image to the latest stable ([#35](https://github.com/epam/edp-codebase-operator/issues/35))
- Update current development version ([#32](https://github.com/epam/edp-codebase-operator/issues/32))
- Update current development version ([#26](https://github.com/epam/edp-codebase-operator/issues/26))
- Add commit rule for pull request template ([#21](https://github.com/epam/edp-codebase-operator/issues/21))
- Bump golang.org/x/net from 0.8.0 to 0.17.0 ([#22](https://github.com/epam/edp-codebase-operator/issues/22))
- Upgrade pull request template ([#21](https://github.com/epam/edp-codebase-operator/issues/21))
- Remove jenkins admin-console perf operator logic ([#18](https://github.com/epam/edp-codebase-operator/issues/18))
- Update current development version ([#16](https://github.com/epam/edp-codebase-operator/issues/16))
- Upgrade Go to 1.20 ([#14](https://github.com/epam/edp-codebase-operator/issues/14))
- Update current development version ([#11](https://github.com/epam/edp-codebase-operator/issues/11))
- Align secret name for new secret approach ([#65](https://github.com/epam/edp-codebase-operator/issues/65))
- Update current development version ([#9](https://github.com/epam/edp-codebase-operator/issues/9))

### Documentation

- Record GitServer HTTPS-only decision and GitHub App terms
- Add agent skills setup and drop KubeRocketAI files
- Correct the GitProvider description in the GitServer CRD
- add CLAUDE.md with repository guidance
- Update changelog file for release notes ([#136](https://github.com/epam/edp-codebase-operator/issues/136))
- Update CHANGELOG md ([#129](https://github.com/epam/edp-codebase-operator/issues/129))
- Add more details regarding telemetry option ([#31](https://github.com/epam/edp-codebase-operator/issues/31))

### Reverts

- [MDTUDDM-673] Save git status in the intermediate operations
- [EPMDEDP-3421] - Fix job+provisioning bug
- [EPMDEDP-868] Add functionality generates correct ssh URL for replication config for Gerrit

### BREAKING CHANGE:


integrations with untrusted certificates report connected=false until their CA is
mounted through caCerts.

GitServers authenticating over SSH to a host outside the seeded providers must have their host
keys added to knownHosts.entries before upgrading. GitServers using token authentication are unaffected.

removed required fields from the GitServer status. CRD should be updated.


[Unreleased]: https://github.com/epam/edp-codebase-operator/compare/v2.38.0...HEAD
