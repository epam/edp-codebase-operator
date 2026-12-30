package stalecheck

import (
	"context"
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/events"
	"sigs.k8s.io/controller-runtime/pkg/client"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
)

const (
	EventReasonBranchStale         = "BranchStale"
	EventReasonBranchStaleResolved = "BranchStaleResolved"
	EventReasonStaleBranchDeleted  = "StaleBranchDeleted"
	EventReasonStaleBranchRetained = "StaleBranchRetained"

	eventActionMarkStale       = "MarkStale"
	eventActionRemoveStaleMark = "RemoveStaleMark"
	eventActionDeleteBranch    = "DeleteBranch"

	// The API server refuses an event with a longer note. The unit is bytes.
	maxEventNoteLength = 1024
)

// Verdict is the result of checking a single CodebaseBranch against the git repository.
type Verdict struct {
	ExistsInGit bool

	// RetainedBy describes the deployment resource that prevents automatic cleanup
	// of a missing branch (empty when the branch exists or is not retained).
	RetainedBy string
}

// StaleBranchAction applies a cleanup strategy decision to a CodebaseBranch based on a Verdict.
type StaleBranchAction interface {
	Apply(ctx context.Context, branch *codebaseApi.CodebaseBranch, verdict Verdict) error
}

// MarkAction marks/unmarks a CodebaseBranch as stale via the Stale status condition
// (source of truth) and the mirrored stale label (for label-selector filtering).
type MarkAction struct {
	client   client.Client
	recorder events.EventRecorder
}

func NewMarkAction(k8sClient client.Client, recorder events.EventRecorder) *MarkAction {
	return &MarkAction{client: k8sClient, recorder: recorder}
}

func (a *MarkAction) Apply(ctx context.Context, branch *codebaseApi.CodebaseBranch, verdict Verdict) error {
	wasStale := meta.IsStatusConditionTrue(branch.Status.Conditions, codebaseApi.ConditionStale)

	if err := a.updateStatusCondition(ctx, branch, verdict); err != nil {
		return err
	}

	if err := a.updateStaleLabel(ctx, branch, verdict); err != nil {
		return err
	}

	a.emitTransitionEvent(branch, wasStale, verdict)

	return nil
}

func (a *MarkAction) updateStatusCondition(
	ctx context.Context,
	branch *codebaseApi.CodebaseBranch,
	verdict Verdict,
) error {
	// Messages are deliberately static so that SetStatusCondition reports a change
	// (and triggers a status write) only on real transitions, not on every periodic check.
	condition := metav1.Condition{
		Type:               codebaseApi.ConditionStale,
		Status:             metav1.ConditionFalse,
		Reason:             codebaseApi.ReasonBranchFoundInGit,
		Message:            "Branch exists in the git repository",
		ObservedGeneration: branch.Generation,
	}

	if !verdict.ExistsInGit {
		condition.Status = metav1.ConditionTrue
		condition.Reason = codebaseApi.ReasonBranchNotFoundInGit
		condition.Message = "Branch was not found in the git repository"

		if verdict.RetainedBy != "" {
			condition.Message = fmt.Sprintf(
				"Branch was not found in the git repository; retained because it is used by %s", verdict.RetainedBy)
		}
	}

	original := branch.DeepCopy()
	if !meta.SetStatusCondition(&branch.Status.Conditions, condition) {
		return nil
	}

	if err := a.client.Status().Patch(ctx, branch, client.MergeFrom(original)); err != nil {
		return fmt.Errorf("failed to patch Stale condition on CodebaseBranch %s: %w", branch.Name, err)
	}

	return nil
}

func (a *MarkAction) updateStaleLabel(ctx context.Context, branch *codebaseApi.CodebaseBranch, verdict Verdict) error {
	value, labeled := branch.Labels[codebaseApi.StaleLabel]

	upToDate := (verdict.ExistsInGit && !labeled) || (!verdict.ExistsInGit && value == "true")
	if upToDate {
		return nil
	}

	original := branch.DeepCopy()

	if verdict.ExistsInGit {
		delete(branch.Labels, codebaseApi.StaleLabel)
	} else {
		if branch.Labels == nil {
			branch.Labels = make(map[string]string, 1)
		}

		branch.Labels[codebaseApi.StaleLabel] = "true"
	}

	if err := a.client.Patch(ctx, branch, client.MergeFrom(original)); err != nil {
		return fmt.Errorf("failed to patch stale label on CodebaseBranch %s: %w", branch.Name, err)
	}

	return nil
}

func (a *MarkAction) emitTransitionEvent(branch *codebaseApi.CodebaseBranch, wasStale bool, verdict Verdict) {
	if !wasStale && !verdict.ExistsInGit {
		if verdict.RetainedBy != "" {
			emitEvent(a.recorder, branch, corev1.EventTypeWarning, EventReasonStaleBranchRetained, eventActionMarkStale,
				fmt.Sprintf("Branch %s was not found in the git repository; it is marked as stale but retained "+
					"because it is used by %s", branch.Spec.BranchName, verdict.RetainedBy))

			return
		}

		emitEvent(a.recorder, branch, corev1.EventTypeWarning, EventReasonBranchStale, eventActionMarkStale,
			fmt.Sprintf("Branch %s was not found in the git repository and is marked as stale", branch.Spec.BranchName))
	}

	if wasStale && verdict.ExistsInGit {
		emitEvent(a.recorder, branch, corev1.EventTypeNormal, EventReasonBranchStaleResolved, eventActionRemoveStaleMark,
			fmt.Sprintf("Branch %s exists in the git repository again, stale mark removed", branch.Spec.BranchName))
	}
}

func emitEvent(
	recorder events.EventRecorder,
	branch *codebaseApi.CodebaseBranch,
	eventType, reason, action, note string,
) {
	if recorder == nil {
		return
	}

	if len(note) > maxEventNoteLength {
		const ellipsis = "..."

		note = strings.ToValidUTF8(note[:maxEventNoteLength-len(ellipsis)], "") + ellipsis
	}

	recorder.Eventf(branch, nil, eventType, reason, action, "%s", note)
}
