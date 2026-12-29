package predicate

import (
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
)

func GitServerCorrected() predicate.Predicate {
	return predicate.Funcs{
		UpdateFunc: func(e event.UpdateEvent) bool {
			oldGitServer, ok := e.ObjectOld.(*codebaseApi.GitServer)
			if !ok {
				return false
			}

			newGitServer, ok := e.ObjectNew.(*codebaseApi.GitServer)
			if !ok {
				return false
			}

			// A corrected secret changes only the status.
			return oldGitServer.Generation != newGitServer.Generation ||
				!oldGitServer.Status.Connected && newGitServer.Status.Connected
		},
		DeleteFunc:  func(event.DeleteEvent) bool { return false },
		GenericFunc: func(event.GenericEvent) bool { return false },
	}
}
