package v2

// GitProviderFactory is the injection seam for tests.
type GitProviderFactory func(cfg Config) Git

func NewGitProviderFactory(cfg Config) Git {
	return NewCLIGitProvider(cfg)
}
