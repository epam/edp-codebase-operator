package webhook

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"k8s.io/apimachinery/pkg/api/equality"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
)

const (
	protectedLabel  = "app.edp.epam.com/edit-protection"
	deleteOperation = "delete"
	updateOperation = "update"
)

// +kubebuilder:webhook:path=/validate-v2-edp-epam-com-v1-gitserver,mutating=false,failurePolicy=fail,sideEffects=None,groups=v2.edp.epam.com,resources=gitservers,verbs=update;delete,versions=v1,name=gitserver.epam.com,admissionReviewVersions=v1
// +kubebuilder:webhook:path=/validate-v2-edp-epam-com-v1-codebaseimagestream,mutating=false,failurePolicy=fail,sideEffects=None,groups=v2.edp.epam.com,resources=codebaseimagestreams,verbs=update;delete,versions=v1,name=codebaseimagestream.epam.com,admissionReviewVersions=v1

// ProtectedLabelValidationWebhook is a webhook for validating the protection label of the resource E.
// E keeps an interface type out of T: controller-runtime accepts one and then panics at each request.
type ProtectedLabelValidationWebhook[E any, T interface {
	*E
	client.Object
}] struct {
}

// SetupWebhookWithManager sets up the webhook with the manager for the resource E.
func (r *ProtectedLabelValidationWebhook[E, T]) SetupWebhookWithManager(mgr ctrl.Manager) error {
	obj := T(new(E))

	err := ctrl.NewWebhookManagedBy(mgr, obj).
		WithValidator(r).
		Complete()
	if err != nil {
		return fmt.Errorf("failed to build %T validation webhook: %w", obj, err)
	}

	return nil
}

// ValidateCreate is a webhook for validating the creation of the ProtectedLabel CR.
func (*ProtectedLabelValidationWebhook[E, T]) ValidateCreate(
	_ context.Context,
	_ T,
) (warnings admission.Warnings, err error) {
	return nil, nil
}

// ValidateUpdate is a webhook for validating the updating of the ProtectedLabel CR.
func (*ProtectedLabelValidationWebhook[E, T]) ValidateUpdate(
	_ context.Context,
	oldObj, newObj T,
) (warnings admission.Warnings, err error) {
	if err = checkResourceProtectionFromModificationOnUpdate(oldObj, newObj); err != nil {
		return nil, err
	}

	return nil, nil
}

// ValidateDelete is a webhook for validating the deleting of the ProtectedLabel CR.
func (*ProtectedLabelValidationWebhook[E, T]) ValidateDelete(
	_ context.Context,
	obj T,
) (warnings admission.Warnings, err error) {
	if err = checkResourceProtectionFromModificationOnDelete(obj); err != nil {
		return nil, err
	}

	return nil, nil
}

func hasProtectedLabel(obj client.Object, operation string) bool {
	return slices.Contains(strings.Split(obj.GetLabels()[protectedLabel], "-"), operation)
}

func isSpecUpdated(oldObj, newObj client.Object) bool {
	switch old := oldObj.(type) {
	case *codebaseApi.Codebase:
		if newCodebase, ok := newObj.(*codebaseApi.Codebase); ok {
			return !equality.Semantic.DeepEqual(old.Spec, newCodebase.Spec)
		}
	case *codebaseApi.CodebaseBranch:
		if newBranch, ok := newObj.(*codebaseApi.CodebaseBranch); ok {
			return !equality.Semantic.DeepEqual(old.Spec, newBranch.Spec)
		}
	case *codebaseApi.CodebaseImageStream:
		if newImageStream, ok := newObj.(*codebaseApi.CodebaseImageStream); ok {
			return !equality.Semantic.DeepEqual(old.Spec, newImageStream.Spec)
		}
	case *codebaseApi.GitServer:
		if newGitServer, ok := newObj.(*codebaseApi.GitServer); ok {
			return !equality.Semantic.DeepEqual(old.Spec, newGitServer.Spec)
		}
	}

	return false
}

func checkResourceProtectionFromModificationOnDelete(obj client.Object) error {
	if hasProtectedLabel(obj, deleteOperation) {
		return errors.New("resource contains label that protects it from deletion")
	}

	return nil
}

func checkResourceProtectionFromModificationOnUpdate(oldObj, newObj client.Object) error {
	if hasProtectedLabel(newObj, updateOperation) && isSpecUpdated(oldObj, newObj) {
		return errors.New("resource contains label that protects it from modification")
	}

	return nil
}
