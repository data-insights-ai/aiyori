// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// cancelAsked cancels the answer an agent step asked for (the step's
// effect id) once nothing waits for it, for the workflow's owner, and
// audits it as a person's stop is (assistant.answer_stopped): it would
// run, and be paid, for nobody. An answer that closed, was never opened
// or is not the run's is left as it is. The call of an agent that
// runs outside ends instead, which its log shows (OutsideAgents).
func (s *Service) cancelAsked(ctx context.Context, w workflows.Workflow, runID uuid.UUID, step workflows.StepRun) error {
	if step.Kind != "agent" || step.EffectID == (uuid.UUID{}) {
		return nil
	}
	ended, err := s.p.OutsideAgents.EndStepCall(ctx, step.EffectID, invocations.OutcomeStopped)
	if err != nil || ended {
		return err
	}
	m, err := s.p.Chat.CancelAnswer(ctx, step.EffectID, runID, actorID(w))
	if errors.Is(err, chat.ErrAnswerClosed) {
		return nil
	}
	if Refused(err) {
		// An upkeep's step opened a run and no answer.
		if s.p.Upkeep == nil {
			return nil
		}
		return s.p.Upkeep.EndUpkeep(ctx, step.EffectID)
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

// cancelAbandoned closes what the steps whose run ended while they
// waited left open (formKinds): the run timed out, the workflow's new
// owner ended it (ownerChanged), or a person's cancel (canceled) could
// not. Of workflowID's runs, or of every workflow's with the zero id.
func (s *Service) cancelAbandoned(ctx context.Context, workflowID uuid.UUID, now time.Time) error {
	var errs []error
	for _, kind := range formKinds {
		abandoned, err := s.p.Store.AbandonedSteps(ctx, kind, workflowID, maxPerRound)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, ab := range abandoned {
			errs = append(errs, s.abandon(ctx, ab, now))
		}
	}
	return errors.Join(errs...)
}

// closeLeft closes what a run that just ended other than by its steps (a
// person canceled it, its owner is lost) left open at once, as a join does
// (closeForm): an agent's answer does not run on until the next round, and
// an ask's buttons and a poll close. The round is the backstop when this
// fails.
func (s *Service) closeLeft(ctx context.Context, r workflows.Run) {
	steps, err := s.p.Store.RunSteps(ctx, r.ID)
	for _, st := range steps {
		if err == nil && slices.Contains(formKinds, st.Kind) && st.State == workflows.StepRunning {
			err = s.abandon(ctx, workflows.Abandoned{
				RunID: r.ID, WorkflowID: r.WorkflowID, RunState: r.State, RunError: r.Error, Step: st,
			}, r.EndedAt)
		}
	}
	if err != nil {
		s.p.Logger.LogAttrs(ctx, slog.LevelWarn, "workflows: what an ended run left open could not be closed",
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
	switch {
	case errors.Is(err, workflows.ErrNotFound):
		// Deleted while a hold keeps the run: what it opened closes as
		// the workflow's account or owner, as before.
		w = ab.Workflow
	case err != nil:
		return err
	}
	end := ab.Step
	end.State, end.Error, end.EndedAt = workflows.StepFailed, ab.RunError, now
	if ab.RunState == workflows.RunCanceled {
		end.State, end.Error = workflows.StepSkipped, ""
	}
	_, err = s.p.Store.SettleAbandoned(ctx, ab, end, func(ctx context.Context) error {
		return s.closeForm(ctx, w, ab.RunID, ab.Step)
	})
	return err
}

// formKinds are the step kinds that leave something open while they
// wait: an agent's answer, an ask's buttons, a poll, a connector's call
// and its question, a first write into a data set. A repeat step in a
// round leaves its record, which ends with the run.
var formKinds = []string{"agent", "ask", "poll", "repeat", "connector", "dataset"}

// closeForm closes what a step that nothing waits for any more left
// open, as who posted it (PosterID): an agent's answer is canceled, an
// ask's buttons and a poll close, a write that waits for a person is
// taken back. One the account may no longer close is left.
func (s *Service) closeForm(ctx context.Context, w workflows.Workflow, runID uuid.UUID, st workflows.StepRun) error {
	switch st.Kind {
	case "agent":
		return s.cancelAsked(ctx, w, runID, st)
	case "connector":
		return s.closeCall(ctx, w, runID, st)
	case "dataset":
		if s.p.DataSets == nil {
			return nil
		}
		return s.p.DataSets.Withdraw(ctx, st.EffectID)
	case "ask", "poll":
		return s.closeMessages(ctx, w, st.EffectID)
	}
	return nil
}

// closeMessages closes the buttons, the form or the poll of messages the
// workflow posted, as who posted them.
func (s *Service) closeMessages(ctx context.Context, w workflows.Workflow, ids ...uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	p, failed, err := s.principal(ctx, PosterID(w))
	if err != nil || failed != nil {
		return err
	}
	for _, id := range ids {
		_, err := s.p.Chat.UpdateInteraction(identity.WithPrincipal(ctx, p), id, chat.InteractionChange{Close: true})
		if err != nil && !Refused(err) {
			return err
		}
	}
	return nil
}

// closeCall withdraws the call of a connector step nothing waits for any
// more, so one that has not gone out never does, and closes the messages
// that ask for it.
func (s *Service) closeCall(ctx context.Context, w workflows.Workflow, runID uuid.UUID, st workflows.StepRun) error {
	if s.p.Connectors != nil {
		if err := s.p.Connectors.EndCall(ctx, st.EffectID); err != nil {
			return err
		}
	}
	questions, err := s.p.Store.Questions(ctx, runID, st.EffectID)
	if err != nil {
		return err
	}
	return s.closeMessages(ctx, w, questions...)
}

// closeOrphans closes what the job's steps opened and still wait on
// (claimed, not ended by the job) once their run ended other than by the
// job: a cancel that looked before the job posted found nothing to
// close, and the step it skipped is no longer the round's. A step the
// store still shows running is the round's, which closes and settles it
// at once. Closing twice does nothing.
func (s *Service) closeOrphans(ctx context.Context, j *job) {
	if len(j.claims) == 0 {
		return
	}
	r, err := s.p.Store.Run(ctx, j.r.ID)
	if err != nil || !r.State.Ended() {
		return
	}
	stored, err := s.p.Store.RunSteps(ctx, r.ID)
	if err != nil {
		return
	}
	var errs []error
	for _, st := range j.claims {
		if slices.Contains(formKinds, st.Kind) && !recorded(j.records, st.Path) && !running(stored, st.Path) {
			errs = append(errs, s.closeForm(ctx, j.w, r.ID, st))
		}
	}
	if err := errors.Join(errs...); err != nil {
		s.p.Logger.LogAttrs(ctx, slog.LevelWarn, "workflows: what a job opened for an ended run could not be closed",
			slog.String("run", r.ID.String()), slog.Any("error", err))
	}
}

func running(steps []workflows.StepRun, path string) bool {
	return slices.ContainsFunc(steps, func(st workflows.StepRun) bool {
		return st.Path == path && st.State == workflows.StepRunning
	})
}

// DropForm closes a form in the chat, as who posted it, and forgets it.
// One its poster may no longer close is only forgotten.
func (s *Service) DropForm(ctx context.Context, f workflows.Form) error {
	if err := s.closeStanding(ctx, f); err != nil {
		return err
	}
	return s.p.Store.DeleteForm(ctx, f.MessageID)
}

func (s *Service) closeStanding(ctx context.Context, f workflows.Form) error {
	if f.PosterID == (uuid.UUID{}) {
		return nil
	}
	p, failed, err := s.principal(ctx, f.PosterID)
	if err != nil || failed != nil {
		return err
	}
	_, err = s.p.Chat.UpdateInteraction(identity.WithPrincipal(ctx, p), f.MessageID, chat.InteractionChange{Close: true})
	if Refused(err) {
		return nil
	}
	return err
}

// dropFormsIn closes the forms an account posted in a place before it
// leaves, as only a member may.
func (s *Service) dropFormsIn(ctx context.Context, accountID, place uuid.UUID) error {
	var errs []error
	for after := (uuid.UUID{}); ; {
		forms, err := s.p.Store.Forms(ctx, after, maxPerRound)
		if err != nil {
			return errors.Join(append(errs, err)...)
		}
		for _, f := range forms {
			if f.PosterID == accountID && f.ChannelID == place {
				errs = append(errs, s.DropForm(ctx, f))
			}
		}
		if len(forms) < maxPerRound {
			return errors.Join(errs...)
		}
		after = forms[len(forms)-1].MessageID
	}
}

// endCall empties the call of a connector step that ended with a move of
// its run, which holds its answer now, and has nobody wait for its
// questions. One whose results the run could not hold (Acted) keeps them
// for a retry. What fails here connectors' purge makes good, and the
// questions show to nobody once their step ended.
func (s *Service) endCall(ctx context.Context, r workflows.Run, st workflows.StepRun) {
	if st.Kind != "connector" || s.p.Connectors == nil {
		return
	}
	var err error
	if !st.Acted() {
		err = s.p.Connectors.EndCall(ctx, st.EffectID)
	}
	if err = errors.Join(err, s.unaskAll(ctx, r.ID, st.EffectID)); err != nil {
		s.p.Logger.LogAttrs(ctx, slog.LevelWarn, "workflows: a connector call could not be emptied",
			slog.String("run", r.ID.String()), slog.Any("error", err))
	}
}

// unaskAll has nobody wait for the questions of a step's call any more.
func (s *Service) unaskAll(ctx context.Context, runID, effect uuid.UUID) error {
	questions, err := s.p.Store.Questions(ctx, runID, effect)
	if err != nil {
		return err
	}
	return s.unask(ctx, runID, effect, questions)
}

// unask has nobody wait for those of the questions any more.
func (s *Service) unask(ctx context.Context, runID, effect uuid.UUID, questions []uuid.UUID) error {
	for _, id := range questions {
		if err := s.p.Store.SetAsked(ctx, workflows.Asked{MessageID: id, RunID: runID, EffectID: effect}, nil); err != nil {
			return err
		}
	}
	return nil
}
