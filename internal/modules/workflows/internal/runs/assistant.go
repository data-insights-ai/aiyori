// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"errors"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
	"github.com/data-insights-ai/aiyori/internal/identity"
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
// limits, audit and rules hold as for any answer. The run's channel, the
// workflow's, pays and counts it in its event rules' runs of the hour,
// wherever the step answers, and the owner's own hour counts it too. The
// owner must be able to post in the place, and the assistant must answer
// there: a member, with the channel's assistants on; nothing is asked
// otherwise. Only the step's instruction instructs; what its references
// name goes along as material, a message by its id, whose text the run
// reads when it starts (ADR 0037, "Data between steps"). The answer's id
// is the step's effect id, so a job that runs twice asks once, and the
// step waits until the answer closed: with an answer it gives the
// message, whose text a later step reads through chat.
func (s *Service) assistant(ctx context.Context, a act) (outcome, error) {
	place, msg, failed, err := s.ownerPosts(a, func() (string, error) { return "?", nil })
	if failed != nil && failed.failed == workflows.ErrorPlaceLost {
		s.leave(ctx, a.w.AccountID, place)
	}
	if err != nil || failed != nil {
		return deref(failed), err
	}
	assistantID, err := targetOf(a, "assistantId")
	if err != nil {
		return outcome{failed: workflows.ErrorStepFailed}, nil //nolint:nilerr // an assistant the run does not hold fails the step
	}
	// Woken, the step finds its answer: what the assistant may do now is
	// the answer's to say.
	switch _, err := s.p.Chat.Message(a.owner, a.claim.EffectID); {
	case err == nil:
		return s.answered(ctx, a, place, msg.ThreadRootID, assistantID)
	case !refused(err):
		return outcome{}, err
	}
	if failed, err := s.answersThere(ctx, assistantID, place); err != nil || failed != nil {
		return deref(failed), err
	}
	instruction, _ := a.step.Fields["instruction"].(string)
	material, messages, err := s.material(a, instruction)
	if err != nil {
		return outcome{}, err
	}
	err = s.p.Chat.WakeAssistant(ctx, wake.Request{
		ReplyID: a.claim.EffectID, AssistantID: assistantID, For: a.w.OwnerID, ChannelID: place, ThreadRootID: msg.ThreadRootID,
		Asked: chat.AskedByWorkflow,
		Wake: chat.Wake{
			Kind: chat.WakeWorkflow, ItemID: a.r.ID, Instruction: instruction, Material: material, Messages: messages,
			BilledChannelID: a.r.ChannelID,
		},
	})
	if refused(err) || errors.Is(err, chat.ErrIDTaken) {
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	if err != nil {
		return outcome{}, err
	}
	return s.answered(ctx, a, place, msg.ThreadRootID, assistantID)
}

// answersThere is nil when the assistant answers in place, read as the
// assistant, as an event rule's is: a member of it, not archived, with
// the channel's assistants on. Failed as assistantLost, which pauses the
// workflow, when it does not.
func (s *Service) answersThere(ctx context.Context, assistantID, place uuid.UUID) (*outcome, error) {
	as := identity.WithPrincipal(ctx, identity.Principal{UserID: assistantID, Role: identity.RoleMember})
	c, err := s.p.Chat.Channel(as, place)
	if err != nil && !refused(err) {
		return nil, err
	}
	if err != nil || c.Role == "" || c.Archived() || c.AssistantMode == chat.AssistantOff {
		return &outcome{failed: workflows.ErrorAssistantLost, lost: true}, nil
	}
	return nil, nil
}

// answered is how the step stands with its answer. Open, it waits until
// the step's deadline; past it the step cancels the answer, so it does
// not run later, and fails as timedOut. Closed by a cap, the hour's runs
// or billing, or because the assistant may not answer there (any more),
// the workflow pauses as the ADR says, whatever the step's onFailure;
// with another problem, or deleted, the step failed. With an answer it
// gives the message, which starts the run's thread there when the step
// has none.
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
		if err := s.p.Chat.CancelAnswer(ctx, reply, a.w.OwnerID); err != nil && !errors.Is(err, chat.ErrAnswerClosed) && !refused(err) {
			return outcome{}, err
		}
		return outcome{failed: workflows.ErrorTimedOut}, nil
	}
	if failed := unanswered(m); failed != nil {
		return *failed, nil
	}
	values := map[string]string{"steps." + a.step.ID + ".message": reply.String()}
	if root == (uuid.UUID{}) && threadMode(a.step) == "run" {
		values[runThread(place)] = reply.String()
	}
	return outcome{values: values, acted: acted(a, place, map[string]string{"messageId": reply.String(), "assistantId": assistantID.String()})}, nil
}

// unanswered is how a closed answer without an answer fails its step:
// deleted or with a problem; nil for an answer.
func unanswered(m chat.MessageView) *outcome {
	switch {
	case m.Deleted():
		return &outcome{failed: workflows.ErrorStepFailed}
	case limited(m.Answer.Problem):
		return &outcome{failed: workflows.ErrorAssistantLimit, lost: true}
	case m.Answer.Problem == chat.ProblemNoAccess || m.Answer.Problem == chat.ProblemDisabled:
		return &outcome{failed: workflows.ErrorAssistantLost, lost: true}
	case m.Answer.Problem != "":
		return &outcome{failed: workflows.ErrorStepFailed}
	}
	return nil
}

// limited reports whether a cap, the hour's runs or billing refused an
// answer (ADR 0037, "Billing": the workflow pauses and says why).
func limited(p chat.AnswerProblem) bool {
	switch p {
	case chat.ProblemRateLimited, chat.ProblemOrganizationLimit, chat.ProblemChannelLimit, chat.ProblemPersonalLimit,
		chat.ProblemPersonLimit, chat.ProblemNoOrganizationKey, chat.ProblemNoChannelKey, chat.ProblemNoPersonalKey,
		chat.ProblemWrongProvider, chat.ProblemUnpriced, chat.ProblemKeyRejected:
		return true
	}
	return false
}

// material is what the instruction's references name, by name: the
// values the run holds, and each message whose text a reference names
// ({{trigger.text}}) by its id, never its text, which the assistant's run
// reads as the owner when it starts. A reference without a value is left
// out.
func (s *Service) material(a act, instruction string) (map[string]string, map[string]uuid.UUID, error) {
	values, messages := map[string]string{}, map[string]uuid.UUID{}
	_, err := engine.Fill(instruction, func(ref string) (string, bool, error) {
		if v, ok := a.r.Data[ref]; ok {
			values[ref] = v
			return v, true, nil
		}
		if prefix, ok := strings.CutSuffix(ref, ".text"); ok {
			if id, err := uuid.Parse(a.r.Data[prefix+".message"]); err == nil {
				messages[ref] = id
			}
		}
		return "", false, nil
	})
	return values, messages, err
}
