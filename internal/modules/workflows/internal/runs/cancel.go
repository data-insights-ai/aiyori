// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"errors"
	"log/slog"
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
	m, err := s.p.Chat.CancelAnswer(ctx, step.EffectID, runID, actorID(w))
	if errors.Is(err, chat.ErrAnswerClosed) || refused(err) {
		return nil
	}
	if err != nil {
		return err
	}
	s.p.Audit.Record(ctx, audit.Entry{
		Action: audit.AssistantAnswerStopped, Target: "messages/" + step.EffectID.String(), Actor: actorID(w), Outcome: audit.OutcomeSuccess,
		Details: map[string]string{
			"assistant": m.AuthorID.String(), "channel": m.ChannelID.String(), "how": string(chat.ProblemCanceled),
			"workflowId": w.ID.String(), "runId": runID.String(),
		},
	})
	return nil
}

// cancelAbandoned cancels the answers of the assistant steps whose run
// ended while they waited: it timed out, or the workflow's new owner
// ended it (ownerChanged), or a person's cancel (canceled) could not.
func (s *Service) cancelAbandoned(ctx context.Context, now time.Time) error {
	abandoned, err := s.p.Store.AbandonedSteps(ctx, "assistant", maxPerRound)
	if err != nil {
		return err
	}
	var errs []error
	for _, ab := range abandoned {
		errs = append(errs, s.abandon(ctx, ab, now))
	}
	return errors.Join(errs...)
}

// canceled cancels the answer the run a person canceled waits for at
// once, so it does not run on until the next round; the round is the
// backstop when this fails.
func (s *Service) canceled(ctx context.Context, r workflows.Run) {
	steps, err := s.p.Store.RunSteps(ctx, r.ID)
	for _, st := range steps {
		if err == nil && st.Kind == "assistant" && st.State == workflows.StepRunning {
			err = s.abandon(ctx, workflows.Abandoned{
				RunID: r.ID, WorkflowID: r.WorkflowID, RunState: r.State, RunError: r.Error, Step: st,
			}, r.EndedAt)
		}
	}
	if err != nil {
		s.p.Logger.LogAttrs(ctx, slog.LevelWarn, "workflows: the answer of a canceled run could not be canceled",
			slog.String("run", r.ID.String()), slog.Any("error", err))
	}
}

// abandon cancels the answer of the step ab found and ends the step with
// its run, skipped when it was canceled, else failed as the run did. The
// store does both under a retry's locks, and only while the run is ended
// and the step still runs with the effect ab found: a retry in between
// reuses the step and its answer, which stay.
func (s *Service) abandon(ctx context.Context, ab workflows.Abandoned, now time.Time) error {
	w, err := s.p.Store.Workflow(ctx, ab.WorkflowID)
	if err != nil && !errors.Is(err, workflows.ErrNotFound) {
		return err
	}
	end := ab.Step
	end.State, end.Error, end.EndedAt = workflows.StepFailed, ab.RunError, now
	if ab.RunState == workflows.RunCanceled {
		end.State, end.Error = workflows.StepSkipped, ""
	}
	_, err = s.p.Store.SettleAbandoned(ctx, ab, end, func(ctx context.Context) error {
		return s.cancelAsked(ctx, w, ab.RunID, ab.Step)
	})
	return err
}
