package gitaccess

import codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"

const (
	gb  = int64(1_000_000_000)
	gib = int64(1) << 30
)

// maxPushBytes returns the size of one push to a Git provider. The size of a pack is an estimate:
// each value keeps a margin to the limit of the cloud host.
//   - GitHub: 2 GB.
//   - Bitbucket Cloud: 3.5 GB.
//   - GitLab.com: 5 GiB. Self-managed GitLab has no limit by default.
//
// Default: the GitHub value.
func maxPushBytes(provider string) int64 {
	switch provider {
	case codebaseApi.GitProviderGitlab:
		return 4 * gib
	case codebaseApi.GitProviderBitbucket:
		return 3 * gb
	default:
		return 3 * gib / 2
	}
}
