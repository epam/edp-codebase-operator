package v1alpha1

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime"
)

func TestAddToScheme(t *testing.T) {
	scheme := runtime.NewScheme()
	require.NoError(t, AddToScheme(scheme))

	assert.True(t, scheme.Recognizes(SchemeGroupVersion.WithKind("Template")))
	assert.True(t, scheme.Recognizes(SchemeGroupVersion.WithKind("TemplateList")))

	// The client encodes the options of a request with the types of the group version.
	assert.True(t, scheme.Recognizes(SchemeGroupVersion.WithKind("ListOptions")))
}
