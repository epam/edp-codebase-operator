package managercache

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/cache"
)

func TestOptions(t *testing.T) {
	t.Parallel()

	cacheOptions, clientOptions := Options("krci")

	assert.Equal(t, map[string]cache.Config{"krci": {}}, cacheOptions.DefaultNamespaces)
	assert.Contains(t, clientOptions.Cache.DisableFor, &corev1.Secret{})

	var secretOptions *cache.ByObject

	for object, options := range cacheOptions.ByObject {
		if _, ok := object.(*corev1.Secret); ok {
			secretOptions = &options
		}
	}

	require.NotNil(t, secretOptions)

	got, err := secretOptions.Transform(&metav1.PartialObjectMetadata{
		ObjectMeta: metav1.ObjectMeta{
			Name:   "ci-gitlab",
			Labels: map[string]string{"app.edp.epam.com/integration-secret": "true"},
			Annotations: map[string]string{
				corev1.LastAppliedConfigAnnotation: `{"stringData":{"token":"s3cr3t-token"}}`,
			},
			ManagedFields: []metav1.ManagedFieldsEntry{{Manager: "kubectl"}},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, &metav1.PartialObjectMetadata{
		ObjectMeta: metav1.ObjectMeta{
			Name:   "ci-gitlab",
			Labels: map[string]string{"app.edp.epam.com/integration-secret": "true"},
		},
	}, got)
}
