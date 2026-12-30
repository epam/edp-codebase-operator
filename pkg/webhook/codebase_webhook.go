package webhook

import (
	"context"
	"fmt"
	"strings"

	"github.com/go-logr/logr"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	v1 "github.com/epam/edp-codebase-operator/v2/api/v1"
	"github.com/epam/edp-codebase-operator/v2/pkg/codebase"
	"github.com/epam/edp-codebase-operator/v2/pkg/util"
)

const listLimit = 1000

// +kubebuilder:webhook:path=/validate-v2-edp-epam-com-v1-codebase,mutating=false,failurePolicy=fail,sideEffects=None,groups=v2.edp.epam.com,resources=codebases,verbs=create;update;delete,versions=v1,name=vcodebase.kb.io,admissionReviewVersions=v1

// CodebaseValidationWebhook is a webhook for validating Codebase CRD.
type CodebaseValidationWebhook struct {
	client client.Client
	log    logr.Logger
}

// NewCodebaseValidationWebhook creates a new webhook for validating Codebase CR.
func NewCodebaseValidationWebhook(k8sClient client.Client, log logr.Logger) *CodebaseValidationWebhook {
	return &CodebaseValidationWebhook{client: k8sClient, log: log.WithName("codebase-webhook")}
}

// SetupWebhookWithManager sets up the webhook with the manager for Codebase CR.
func (r *CodebaseValidationWebhook) SetupWebhookWithManager(mgr ctrl.Manager) error {
	err := ctrl.NewWebhookManagedBy(mgr, &v1.Codebase{}).
		WithValidator(r).
		Complete()
	if err != nil {
		return fmt.Errorf("failed to build Codebase validation webhook: %w", err)
	}

	return nil
}

var _ admission.Validator[*v1.Codebase] = &CodebaseValidationWebhook{}

// ValidateCreate is a webhook for validating the creation of the Codebase CR.
func (r *CodebaseValidationWebhook) ValidateCreate(
	ctx context.Context,
	createdCodebase *v1.Codebase,
) (warnings admission.Warnings, err error) {
	req, err := admission.RequestFromContext(ctx)
	if err != nil {
		return nil, apierrors.NewBadRequest(fmt.Errorf("expected admission.Request in ctx: %w", err).Error())
	}

	r.log.Info("validate create", "name", req.Name)

	if err = validateCodBaseName(createdCodebase.Name); err != nil {
		return nil, err
	}

	if err = checkLanguage(createdCodebase); err != nil {
		return nil, fmt.Errorf("codebase %s is invalid: %w", createdCodebase.Name, err)
	}

	if err = IsCodebaseValid(createdCodebase); err != nil {
		return nil, fmt.Errorf("codebase %s is invalid: %w", createdCodebase.Name, err)
	}

	if err = util.CheckCloneSourceURL(createdCodebase); err != nil {
		return nil, fmt.Errorf("codebase %s is invalid: %w", createdCodebase.Name, err)
	}

	if util.TrimGitFromURL(createdCodebase.Spec.GitUrlPath) == "" {
		return nil, fmt.Errorf("gitUrlPath %s is invalid", createdCodebase.Spec.GitUrlPath)
	}

	codeBases := &v1.CodebaseList{}
	if err := r.client.List(ctx, codeBases, client.InNamespace(req.Namespace), client.Limit(listLimit)); err != nil {
		return nil, fmt.Errorf("failed to list codebases: %w", err)
	}

	newPath := canonicalGitUrlPath(createdCodebase.Spec.GitUrlPath)

	for i := range codeBases.Items {
		existing := &codeBases.Items[i]

		if strings.EqualFold(canonicalGitUrlPath(existing.Spec.GitUrlPath), newPath) {
			return nil, fmt.Errorf(
				"codebase %s with GitUrlPath %s already exists on GitServer %s",
				existing.Name,
				existing.Spec.GitUrlPath,
				existing.Spec.GitServer,
			)
		}
	}

	return nil, nil
}

// canonicalGitUrlPath drops what does not change the repository a Git URL path names.
func canonicalGitUrlPath(gitUrlPath string) string {
	segments := strings.FieldsFunc(gitUrlPath, func(r rune) bool { return r == '/' })

	return strings.Trim(util.TrimGitFromURL(strings.Join(segments, "/")), "/")
}

// ValidateUpdate is a webhook for validating the updating of the Codebase CR.
func (r *CodebaseValidationWebhook) ValidateUpdate(
	ctx context.Context,
	oldCodebase, updatedCodebase *v1.Codebase,
) (warnings admission.Warnings, err error) {
	req, err := admission.RequestFromContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("expected admission.Request in ctx: %w", err)
	}

	r.log.Info("validate update", "name", req.Name)

	if err = checkLanguageOnUpdate(oldCodebase, updatedCodebase); err != nil {
		return nil, fmt.Errorf("codebase %s is invalid: %w", updatedCodebase.Name, err)
	}

	if err = IsCodebaseValid(updatedCodebase); err != nil {
		return nil, fmt.Errorf("codebase %s is invalid: %w", updatedCodebase.Name, err)
	}

	if err = checkCloneSourceURLOnUpdate(oldCodebase, updatedCodebase); err != nil {
		return nil, fmt.Errorf("codebase %s is invalid: %w", updatedCodebase.Name, err)
	}

	if err = checkResourceProtectionFromModificationOnUpdate(oldCodebase, updatedCodebase); err != nil {
		return nil, err
	}

	return nil, nil
}

// A Codebase with a stored language that the rule refuses must stay writable:
// the operator removes its finalizer with an update.
func checkLanguageOnUpdate(old, updated *v1.Codebase) error {
	if old.Spec.Lang == updated.Spec.Lang {
		return nil
	}

	return checkLanguage(updated)
}

// A Codebase with a stored URL that the rule refuses must stay writable.
// The ".git" suffix does not count: the operator rewrites it.
func checkCloneSourceURLOnUpdate(old, updated *v1.Codebase) error {
	if old.Spec.Strategy == updated.Spec.Strategy &&
		util.TrimGitFromURL(util.CloneSourceURL(old)) == util.TrimGitFromURL(util.CloneSourceURL(updated)) {
		return nil
	}

	return util.CheckCloneSourceURL(updated)
}

// ValidateDelete is a webhook for validating the deleting of the Codebase CR.
func (r *CodebaseValidationWebhook) ValidateDelete(
	ctx context.Context,
	deletedCodebase *v1.Codebase,
) (warnings admission.Warnings, err error) {
	req, err := admission.RequestFromContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("expected admission.Request in ctx: %w", err)
	}

	r.log.Info("validate delete", "name", req.Name)

	if err = checkResourceProtectionFromModificationOnDelete(deletedCodebase); err != nil {
		return nil, err
	}

	refs, err := codebase.FindCodebaseUsage(ctx, r.client, deletedCodebase)
	if err != nil {
		return nil, fmt.Errorf("failed to check Codebase usage: %w", err)
	}

	if len(refs) > 0 {
		return nil, newBlockedByUsageError(
			v1.GroupVersion.WithResource("codebases").GroupResource(),
			codebaseKind,
			deletedCodebase.Name,
			refs,
		)
	}

	return nil, nil
}
