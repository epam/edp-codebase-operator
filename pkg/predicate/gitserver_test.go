package predicate

import (
	"testing"

	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
)

func TestGitServerCorrected(t *testing.T) {
	t.Parallel()

	gitServer := func(generation int64, connected bool) *codebaseApi.GitServer {
		return &codebaseApi.GitServer{
			ObjectMeta: metav1.ObjectMeta{Generation: generation},
			Status:     codebaseApi.GitServerStatus{Connected: connected},
		}
	}

	updates := map[string]struct {
		objectOld client.Object
		objectNew client.Object
		want      bool
	}{
		"spec changed":        {objectOld: gitServer(1, true), objectNew: gitServer(2, true), want: true},
		"becomes connected":   {objectOld: gitServer(1, false), objectNew: gitServer(1, true), want: true},
		"stays connected":     {objectOld: gitServer(1, true), objectNew: gitServer(1, true), want: false},
		"stays not connected": {objectOld: gitServer(1, false), objectNew: gitServer(1, false), want: false},
		"connection lost":     {objectOld: gitServer(1, true), objectNew: gitServer(1, false), want: false},
		"old is no GitServer": {objectOld: &codebaseApi.Codebase{}, objectNew: gitServer(2, true), want: false},
		"new is no GitServer": {objectOld: gitServer(1, false), objectNew: &codebaseApi.Codebase{}, want: false},
	}

	for name, tt := range updates {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := GitServerCorrected().Update(event.UpdateEvent{ObjectOld: tt.objectOld, ObjectNew: tt.objectNew})
			assert.Equal(t, tt.want, got)
		})
	}

	assert.True(t, GitServerCorrected().Create(event.CreateEvent{Object: gitServer(1, false)}))
	assert.False(t, GitServerCorrected().Delete(event.DeleteEvent{Object: gitServer(1, true)}))
	assert.False(t, GitServerCorrected().Generic(event.GenericEvent{Object: gitServer(1, true)}))
}
