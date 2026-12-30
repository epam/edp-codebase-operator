package v1

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime"
)

func TestAddToScheme(t *testing.T) {
	scheme := runtime.NewScheme()
	require.NoError(t, AddToScheme(scheme))

	for _, kind := range []string{
		"CDStageDeploy",
		"Codebase",
		"CodebaseBranch",
		"CodebaseImageStream",
		"GitServer",
		"JiraIssueMetadata",
		"JiraServer",
		"QuickLink",
	} {
		assert.True(t, scheme.Recognizes(GroupVersion.WithKind(kind)), kind)
		assert.True(t, scheme.Recognizes(GroupVersion.WithKind(kind+"List")), kind+"List")
	}

	// The client encodes the options of a request with the types of the group version.
	assert.True(t, scheme.Recognizes(GroupVersion.WithKind("ListOptions")))
}
