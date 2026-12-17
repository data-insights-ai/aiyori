// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answers

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/notices"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// maxStepTool bounds a step's tool name.
const maxStepTool = 100

// StopJob is what the work role does when an answer was stopped: end its
// run where it is, a model call, a sandbox or a wait for the person.
// Chat enqueues it in the transaction that stops the answer.
type StopJob struct {
	ReplyID     uuid.UUID
	AssistantID uuid.UUID
}

// StepAnswer adds a step to the caller's open answer and tells readers
// (answer.updated). Only the assistant it belongs to writes it, while it
// is open and it may write there; a step that repeats the last one
// changes nothing, and past MaxAnswerSteps the oldest goes. The text is
// cut to MaxStepText characters. A held answer takes no step
// (chat.ErrAnswerHeld): everyone reads its steps.
func (s *Service) StepAnswer(ctx context.Context, replyID uuid.UUID, step chat.AnswerStep) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	step.Text, step.Tool, step.To = cut(strings.TrimSpace(step.Text), chat.MaxStepText), cut(step.Tool, maxStepTool), cut(step.To, chat.MaxStepText)
	if step.Text == "" && step.Tool == "" {
		return fmt.Errorf("%w: a step names what it does", chat.ErrInvalidInput)
	}
	if err := s.k.MayWrite(ctx, replyID); err != nil {
		return err
	}
	step.At = s.k.Now()
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		reply, err := tx.MessageForUpdate(ctx, replyID)
		if err != nil {
			return err
		}
		if err := reply.ShowsMore(p.UserID); err != nil {
			return err
		}
		steps := reply.Answer.Steps
		if n := len(steps); n > 0 && steps[n-1].Text == step.Text && steps[n-1].Tool == step.Tool && steps[n-1].Rule == step.Rule && steps[n-1].To == step.To {
			return nil
		}
		steps = append(steps, step)
		steps = steps[max(len(steps)-chat.MaxAnswerSteps, 0):]
		events.Add(chat.MessageEvent(chat.AnswerUpdated, reply))
		return tx.SetAnswerSteps(ctx, replyID, steps)
	})
}

// StopAnswer ends an open answer for the caller, who is the person it is
// for or an owner or admin of its conversation (not of a direct one,
// where only that person stops it): canceled (ProblemCanceled), or
// taken over (ProblemTakenOver), which leaves the steps, the text and the
// files on the answer for them. It enqueues the work role's StopJob in
// the same transaction, which ends the run where it is, and tells
// readers (answer.updated); the person it is for hears of it unless they
// stopped it themselves. Anyone else is ErrForbidden; an answer that is
// closed is ErrAnswerClosed.
func (s *Service) StopAnswer(ctx context.Context, replyID uuid.UUID, problem chat.AnswerProblem) (chat.MessageView, error) {
	if problem != chat.ProblemCanceled && problem != chat.ProblemTakenOver {
		return chat.MessageView{}, fmt.Errorf("%w: an answer is canceled or taken over", chat.ErrInvalidInput)
	}
	m, a, err := s.k.Message(ctx, replyID)
	if err != nil {
		return chat.MessageView{}, err
	}
	if m.Answer.State == "" || m.Deleted() {
		return chat.MessageView{}, chat.ErrNotFound
	}
	if m.Answer.For != a.Caller.UserID && a.Manage() != nil {
		return chat.MessageView{}, chat.ErrForbidden
	}
	err = chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		reply, err := tx.MessageForUpdate(ctx, replyID)
		if err != nil {
			return err
		}
		if !reply.Answer.Open() || reply.Deleted() {
			return chat.ErrAnswerClosed
		}
		at := s.k.Now()
		if err := tx.StopAnswer(ctx, replyID, problem, a.Caller.UserID, at); err != nil {
			return err
		}
		if err := s.k.AnswerClosed(ctx, replyID, chat.Answer{State: chat.AnswerFailed, Problem: problem}); err != nil {
			return err
		}
		reply.Answer.ClosedAt = at
		events.Add(chat.AnswerClosedEvent(reply))
		if err := tx.EnqueueStop(ctx, StopJob{ReplyID: replyID, AssistantID: reply.AuthorID}); err != nil {
			return fmt.Errorf("enqueue stop: %w", err)
		}
		return s.notifyStopped(ctx, tx, reply, a.Caller.UserID)
	})
	if err != nil {
		return chat.MessageView{}, err
	}
	return s.k.View(ctx, replyID)
}

// notifyStopped ends a waiting answer's notification and tells the person
// it is for, unless they stopped it, that it ended without an answer.
func (s *Service) notifyStopped(ctx context.Context, tx Store, reply chat.Message, by uuid.UUID) error {
	if reply.Answer.State == chat.AnswerWaiting {
		if err := tx.Notify(ctx, notify.Gone{MessageID: reply.ID, ChannelID: reply.ChannelID}); err != nil {
			return err
		}
	}
	if reply.Answer.For == by {
		return nil
	}
	return notices.Answered(ctx, tx, reply, chat.AnswerFailed, nil)
}

// cut is s within n characters.
func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// CancelAnswer ends the open answer that workflow run runID's assistant
// step opened (Answer.WorkflowRun) as canceled, by whom the caller names,
// checking no caller: the workflows module cancels it once nothing waits
// for it, so it does not run later. It enqueues the work role's StopJob
// in the same transaction and tells readers, as StopAnswer does; nobody
// waits to be told, and the caller audits it. Any other answer, of a
// person, a rule or another run, is ErrForbidden, a closed one
// ErrAnswerClosed. It returns the answer as it was, for the audit.
func (s *Service) CancelAnswer(ctx context.Context, replyID, runID, by uuid.UUID) (chat.Message, error) {
	var canceled chat.Message
	err := chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		reply, err := tx.MessageForUpdate(ctx, replyID)
		if err != nil {
			return err
		}
		switch {
		case reply.Answer.State == "" || reply.Deleted():
			return chat.ErrNotFound
		case runID == (uuid.UUID{}) || reply.Answer.WorkflowRun != runID:
			return chat.ErrForbidden
		case !reply.Answer.Open():
			return chat.ErrAnswerClosed
		}
		at := s.k.Now()
		canceled = reply
		if err := tx.StopAnswer(ctx, replyID, chat.ProblemCanceled, by, at); err != nil {
			return err
		}
		if err := s.k.AnswerClosed(ctx, replyID, chat.Answer{State: chat.AnswerFailed, Problem: chat.ProblemCanceled}); err != nil {
			return err
		}
		reply.Answer.ClosedAt = at
		events.Add(chat.AnswerClosedEvent(reply))
		if err := tx.EnqueueStop(ctx, StopJob{ReplyID: replyID, AssistantID: reply.AuthorID}); err != nil {
			return fmt.Errorf("enqueue stop: %w", err)
		}
		if reply.Answer.State == chat.AnswerWaiting {
			return tx.Notify(ctx, notify.Gone{MessageID: replyID, ChannelID: reply.ChannelID})
		}
		return nil
	})
	return canceled, err
}
