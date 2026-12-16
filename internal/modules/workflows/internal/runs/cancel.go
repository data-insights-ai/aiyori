// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// cancelAsked cancels the answer an assistant step asked for (the step's
// effect id) once nothing waits for it, for the workflow's owner, and
// audits it as a person's stop is (assistant.answer_stopped): it would
// run, and be paid, for nobody. An answer that closed, was never opened
// or is not the run's is left as it is.
func (s *Service) cancelAsked(ctx context.Context, w workflows.Workflow, runID uuid.UUID, step workflows.StepRun) error {
	if step.Kind != "assistant" || step.EffectID == (uuid.UUID{}) {
		return nil
	}
	m, err := s.p.Chat.CancelAnswer(ctx, step.EffectID, runID, w.OwnerID)
	if errors.Is(err, chat.ErrAnswerClosed) || refused(err) {
		return nil
	}
	if err != nil {
		return err
	}
	s.p.Audit.Record(ctx, audit.Entry{
		Action: audit.AssistantAnswerStopped, Target: "messages/" + step.EffectID.String(), Actor: w.OwnerID, Outcome: audit.OutcomeSuccess,
		Details: map[string]string{
			"assistant": m.AuthorID.String(), "channel": m.ChannelID.String(), "how": string(chat.ProblemCanceled),
			"workflowId": w.ID.String(), "runId": runID.String(),
		},
	})
	return nil
}

// cancelAbandoned cancels the answers of the assistant steps whose run
// ended while they waited: a person canceled it, it timed out, or the
// workflow's new owner ended it (ownerChanged). The step ends with the
// run, skipped when it was canceled, else failed as the run did.
func (s *Service) cancelAbandoned(ctx context.Context, now time.Time) error {
	abandoned, err := s.p.Store.AbandonedSteps(ctx, "assistant", maxPerRound)
	if err != nil {
		return err
	}
	var errs []error
	for _, ab := range abandoned {
		w, err := s.p.Store.Workflow(ctx, ab.WorkflowID)
		if err != nil && !errors.Is(err, workflows.ErrNotFound) {
			errs = append(errs, err)
			continue
		}
		if err := s.cancelAsked(ctx, w, ab.RunID, ab.Step); err != nil {
			errs = append(errs, err)
			continue
		}
		st := ab.Step
		st.State, st.Error, st.EndedAt = workflows.StepFailed, ab.RunError, now
		if ab.RunState == workflows.RunCanceled {
			st.State, st.Error = workflows.StepSkipped, ""
		}
		errs = append(errs, s.p.Store.EndStep(ctx, ab.RunID, st))
	}
	return errors.Join(errs...)
}
