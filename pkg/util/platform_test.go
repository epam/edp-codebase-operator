package util

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	coreV1 "k8s.io/api/core/v1"
	metaV1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestGetSecret_ShouldPass(t *testing.T) {
	secret := &coreV1.Secret{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "stub-name",
			Namespace: "stub-namespace",
		},
		Data: map[string][]byte{
			"username": []byte("user"),
			"password": []byte("pass"),
		},
	}
	scheme := runtime.NewScheme()
	scheme.AddKnownTypes(coreV1.SchemeGroupVersion, secret)
	fakeCl := fake.NewClientBuilder().WithScheme(scheme).WithRuntimeObjects(secret).Build()

	gs, err := GetSecret(fakeCl, "stub-name", "stub-namespace")

	assert.Equal(t, gs.Name, "stub-name")
	assert.NoError(t, err)
}

func TestGetSecret_ShouldFail(t *testing.T) {
	s := &coreV1.Secret{
		ObjectMeta: metaV1.ObjectMeta{
			Name:      "stub-name",
			Namespace: "stub-namespace",
		},
	}

	scheme := runtime.NewScheme()
	scheme.AddKnownTypes(coreV1.SchemeGroupVersion, s)
	fakeCl := fake.NewClientBuilder().WithScheme(scheme).WithRuntimeObjects(s).Build()

	gs, err := GetSecret(fakeCl, "non-existing-stub-name", "stub-namespace")

	assert.Nil(t, gs)
	assert.Error(t, err)

	if !strings.Contains(err.Error(), "secrets \"non-existing-stub-name\" not found") {
		t.Fatalf("wrong error returned: %s", err.Error())
	}
}

func TestGetWatchNamespace_IsDefined(t *testing.T) {
	t.Setenv("WATCH_NAMESPACE", "namespace")

	ns, err := GetWatchNamespace()
	assert.Equal(t, ns, "namespace")
	assert.NoError(t, err)
}

func TestGetWatchNamespace_NotDefined(t *testing.T) {
	ns, err := GetWatchNamespace()
	assert.Equal(t, ns, "")
	assert.Error(t, err)

	if !strings.Contains(err.Error(), "WATCH_NAMESPACE must be set") {
		t.Fatalf("wrong error returned: %s", err.Error())
	}
}

func TestGetDebugMode_IsDefined(t *testing.T) {
	t.Setenv("DEBUG_MODE", "true")

	d, err := GetDebugMode()
	assert.True(t, d)
	assert.NoError(t, err)
}

func TestGetDebugMode_NotDefined(t *testing.T) {
	d, err := GetDebugMode()
	assert.False(t, d)
	assert.Nil(t, err)
}

func TestGetDebugMode_ShouldFailOnConvertToBool(t *testing.T) {
	t.Setenv("DEBUG_MODE", "6")

	d, err := GetDebugMode()
	assert.False(t, d)
	assert.Error(t, err)

	if !strings.Contains(err.Error(), "strconv.ParseBool: parsing \"6\": invalid syntax") {
		t.Fatalf("wrong error returned: %s", err.Error())
	}
}
