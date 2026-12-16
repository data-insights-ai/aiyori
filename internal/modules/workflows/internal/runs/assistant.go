// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
)

// assistantDeadline is how long an assistant step waits for its answer
// to close; chat closes an answer whose run stalls well before.
const assistantDeadline = time.Hour

// AnswerChanged wakes the run whose assistant step waits on the answer
// messageID, once the answer closed (chat's answer.updated, which also
// comes each time a streaming answer grows, so only a close wakes). An
// answer the owner can no longer read wakes the run too: its step finds
// out why.
func (s *Service) AnswerChanged(ctx context.Context, messageID uuid.UUID) error {
	r, err := s.p.Store.RunAtStep(ctx, messageID)
	if errors.Is(err, workflows.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	w, err := s.p.Store.Workflow(ctx, r.WorkflowID)
	if errors.Is(err, workflows.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	owner, ok, err := s.placeOfOwner(ctx, w, r.ChannelID)
	if err != nil {
		return err
	}
	if ok {
		m, err := s.p.Chat.Message(owner, messageID)
		if err != nil && !refused(err) {
			return err
		}
		if err == nil && m.Answer.Open() && !m.Deleted() {
			return nil
		}
	}
	_, err = s.p.Store.WakeStep(ctx, messageID, s.p.Now())
	return err
}

// assistant runs the step's assistant in its place for the workflow's
// owner, through the assistants' own path (chat's wake): their budget,
// limits, audit and rules hold as for any answer, the channel side pays,
// and the run counts in the owner's hour and the channel's event-rule
// runs. The owner must be able to ask there: post in the place. Only
// the step's instruction instructs; what its references name goes along
// as material (ADR 0037, "Data between steps"). The answer's id is the
// step's effect id, so a job that runs twice asks once, and the step
// waits until the answer closed: with an answer it gives the message,
// whose text a later step reads through chat; a problem fails it.
func (s *Service) assistant(ctx context.Context, a act) (outcome, error) {
	place, root, failed, err := s.askPlace(ctx, a)
	if failed != nil && failed.lost {
		s.leave(ctx, a.w.AccountID, place)
	}
	if err != nil || failed != nil {
		return deref(failed), err
	}
	assistantID, err := targetOf(a, "assistantId")
	if err != nil {
		return outcome{failed: workflows.ErrorStepFailed}, nil //nolint:nilerr // an assistant the run does not hold fails the step
	}
	instruction, _ := a.step.Fields["instruction"].(string)
	material, err := s.material(a, instruction)
	if err != nil {
		return outcome{}, err
	}
	err = s.p.Chat.WakeAssistant(ctx, wake.Request{
		ReplyID: a.claim.EffectID, AssistantID: assistantID, For: a.w.OwnerID, ChannelID: place, ThreadRootID: root, Asked: chat.AskedByWorkflow,
		Wake: chat.Wake{Kind: chat.WakeWorkflow, ItemID: a.r.ID, Instruction: instruction, Material: material},
	})
	if refused(err) || errors.Is(err, chat.ErrIDTaken) {
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	if err != nil {
		return outcome{}, err
	}
	return s.answered(ctx, a, place, root, assistantID)
}

// answered is how the step stands with its answer: open, it waits until
// the step's deadline and then fails as timedOut; closed with a problem or
// deleted, it failed; closed with an answer, it gives the message, which
// starts the run's thread there when the step has none.
func (s *Service) answered(ctx context.Context, a act, place, root, assistantID uuid.UUID) (outcome, error) {
	reply := a.claim.EffectID
	m, err := s.p.Chat.Message(a.owner, reply)
	if refused(err) {
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	if err != nil {
		return outcome{}, err
	}
	if m.Answer.Open() && !m.Deleted() {
		if deadline := a.claim.StartedAt.Add(assistantDeadline); a.now.Before(deadline) {
			return outcome{waitUntil: deadline, values: map[string]string{}}, nil
		}
		return outcome{failed: workflows.ErrorTimedOut}, nil
	}
	if m.Deleted() || m.Answer.Problem != "" {
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	values := map[string]string{"steps." + a.step.ID + ".message": reply.String()}
	if root == (uuid.UUID{}) && threadMode(a.step) == "run" {
		values[runThread(place)] = reply.String()
	}
	s.acted(ctx, a, place, map[string]string{"messageId": reply.String(), "assistantId": assistantID.String()})
	return outcome{values: values}, nil
}

// askPlace is the step's place and thread, once the owner may ask an
// assistant there: post in it, and it is neither a direct conversation
// nor encrypted; failed as placeLost when they may not.
func (s *Service) askPlace(ctx context.Context, a act) (uuid.UUID, uuid.UUID, *outcome, error) {
	lost := &outcome{failed: workflows.ErrorPlaceLost, lost: true}
	place, err := s.place(a)
	if err != nil {
		return uuid.UUID{}, uuid.UUID{}, &outcome{failed: workflows.ErrorStepFailed}, nil //nolint:nilerr // a place the engine cannot read fails the step
	}
	c, err := s.p.Chat.Channel(a.owner, place)
	if refused(err) || err == nil && (c.Encrypted || c.Kind == chat.KindDirect) {
		return place, uuid.UUID{}, lost, nil
	}
	if err != nil {
		return place, uuid.UUID{}, nil, err
	}
	root, err := s.thread(a, place)
	if err != nil {
		return place, uuid.UUID{}, nil, err
	}
	if err := s.p.Chat.CanPost(a.owner, place, chat.NewMessage{Markdown: "?", ThreadRootID: root}); err != nil {
		if refused(err) {
			return place, root, lost, nil
		}
		return place, root, nil, err
	}
	return place, root, nil, nil
}

// material is what the instruction's references name, by name, read as
// the owner: a message's text through chat, the rest as the run holds
// it. A reference without a value is left out.
func (s *Service) material(a act, instruction string) (map[string]string, error) {
	resolve := s.resolver(a)
	out := map[string]string{}
	_, err := engine.Fill(instruction, func(ref string) (string, bool, error) {
		v, ok, err := resolve(ref)
		if ok && err == nil {
			out[ref] = v
		}
		return v, ok, err
	})
	return out, err
}
