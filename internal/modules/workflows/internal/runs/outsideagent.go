// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

// An agent step that asks an agent that runs outside
// (docs/explanation/workflows.md, "An agent that runs outside"): the step
// posts its instruction as a message that mentions the agent and waits for
// the call it opened (invocations' stepcalls) to be answered.

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/stepask"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
)

// lookAgain is how often a step that waits for an agent outside looks
// whether its call ended without an answer (its webhook never took it, its
// owner left), which posts nothing that could wake it.
const lookAgain = 10 * time.Minute

// OutsideAgents are the calls agent steps make of agents that run
// outside; the invocations module answers it.
type OutsideAgents interface {
	// StepCall is the call of agent a step asked with message; false for
	// none.
	StepCall(ctx context.Context, agent, message uuid.UUID) (invocations.Invocation, bool, error)
	// StepCallAnswered is the call the message p answers or answered; false
	// for none.
	StepCallAnswered(ctx context.Context, p invocations.Posted) (invocations.Invocation, bool, error)
	// AnswerStepCall closes a member's open call as answered by reply.
	AnswerStepCall(ctx context.Context, id, reply uuid.UUID) error
	// EndStepCall closes the open call a step asked with message, and says
	// whether there was one.
	EndStepCall(ctx context.Context, message uuid.UUID, outcome invocations.Outcome) (bool, error)
}

// noOutsideAgents is a core without the invocations module (tests): no
// call was made.
type noOutsideAgents struct{}

func (noOutsideAgents) StepCall(context.Context, uuid.UUID, uuid.UUID) (invocations.Invocation, bool, error) {
	return invocations.Invocation{}, false, nil
}

func (noOutsideAgents) StepCallAnswered(context.Context, invocations.Posted) (invocations.Invocation, bool, error) {
	return invocations.Invocation{}, false, nil
}

func (noOutsideAgents) AnswerStepCall(context.Context, uuid.UUID, uuid.UUID) error { return nil }

func (noOutsideAgents) EndStepCall(context.Context, uuid.UUID, invocations.Outcome) (bool, error) {
	return false, nil
}

// outsideDeadline is when a step stops waiting for an agent that runs
// outside, counted from when it started.
func outsideDeadline(a act) time.Time {
	minutes, ok := a.step.Fields["deadlineMinutes"].(float64)
	if !ok {
		minutes = definition.AgentWaitDefault
	}
	return a.claim.StartedAt.Add(time.Duration(min(minutes, definition.AgentWaitMax)) * time.Minute)
}

// asksOutside reports whether the step's agent is one that runs outside.
func (s *Service) asksOutside(ctx context.Context, a act) (uuid.UUID, bool, error) {
	id, err := targetOf(a, "agentId")
	if err != nil {
		return id, false, nil //nolint:nilerr // askAgent fails a step whose agent the run does not hold
	}
	kinds, err := s.p.Accounts.Kinds(ctx, []uuid.UUID{id})
	return id, kinds[id] == identity.KindService, err
}

// askOutside asks an agent that runs outside for the workflow's owner and
// waits for its answer. A step that fails ends its call: a late answer
// wakes nothing, and one of an agent that is no member is refused.
func (s *Service) askOutside(ctx context.Context, a act, agent uuid.UUID) (outcome, error) {
	out, err := s.outsideAnswer(ctx, a, agent)
	if err != nil || out.failed == "" {
		return out, err
	}
	ended := invocations.OutcomeStopped
	if out.failed == workflows.ErrorAgentTimedOut {
		ended = invocations.OutcomeTimedOut
	}
	_, err = s.p.OutsideAgents.EndStepCall(ctx, a.claim.EffectID, ended)
	return out, err
}

// outsideAnswer posts the instruction once, under the step's effect id, as
// a post does and mentioning the agent, and reads how the call it opened
// stands. The invocations rules decide whether the workflow's owner may
// ask the agent there, a member or not, as for a mention of theirs.
func (s *Service) outsideAnswer(ctx context.Context, a act, agent uuid.UUID) (outcome, error) {
	lost := outcome{failed: workflows.ErrorAgentLost, lost: true}
	active, err := s.p.Accounts.ActiveOf(ctx, []uuid.UUID{agent})
	if err != nil {
		return outcome{}, err
	}
	if len(active) == 0 {
		return lost, nil
	}
	asker, err := identity.PrincipalFrom(a.owner)
	if err != nil {
		return outcome{}, err
	}
	deadline := outsideDeadline(a)
	p, failed, err := s.postText(ctx, a, func() (string, error) { return s.question(a, agent) }, func(m *chat.NewMessage) {
		m.Asks = &chat.AgentAsk{AgentID: agent, Asker: asker, Until: deadline}
	})
	if err != nil || failed != nil {
		return deref(failed), err
	}
	// The answer is the step's message, not the question.
	delete(p.values, "steps."+a.step.ID+".message")
	if p.m.Deleted() {
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	call, asked, err := s.p.OutsideAgents.StepCall(ctx, agent, p.m.ID)
	if err != nil {
		return outcome{}, err
	}
	if !asked {
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	return s.outsideCall(a, p, call, deadline)
}

// question is the message that asks agent: the instruction as its owner
// wrote it, and what its references name apart from it as material, as a
// hosted agent gets them (material): others wrote those values, and in the
// instruction the agent would take them for the owner's words. A person is
// their id, and a reference without a value is left out.
func (s *Service) question(a act, agent uuid.UUID) (string, error) {
	instruction, _ := a.step.Fields["instruction"].(string)
	resolve, values := s.resolver(a), map[string]string{}
	_, err := engine.Fill(instruction, func(ref string) (string, bool, error) {
		v, ok, err := resolve(ref)
		if ok && err == nil {
			values[ref] = v
		}
		return "", ok, err
	})
	if err != nil {
		return "", err
	}
	return stepask.Text(agent, instruction, values)
}

// outsideCall is how the step stands with its call: answered, it gives the
// answer's message, whose text a later step reads through chat; open, it
// waits until its deadline and then fails as agentTimedOut; ended otherwise,
// it fails with why.
func (s *Service) outsideCall(a act, p posted, call invocations.Invocation, deadline time.Time) (outcome, error) {
	switch call.Outcome {
	case invocations.OutcomeAnswered:
		p.values["steps."+a.step.ID+".message"] = call.ReplyID.String()
		return outcome{values: p.values, acted: acted(a, p.place, map[string]string{
			"messageId": p.m.ID.String(), "answerId": call.ReplyID.String(), "agentId": call.AgentID.String(),
		})}, nil
	case "":
		if !a.now.Before(deadline) {
			return outcome{failed: workflows.ErrorAgentTimedOut}, nil
		}
		until := a.now.Add(lookAgain)
		if until.After(deadline) {
			until = deadline
		}
		return outcome{waitUntil: until, values: p.values}, nil
	case invocations.OutcomeTimedOut:
		return outcome{failed: workflows.ErrorAgentTimedOut}, nil
	case invocations.OutcomeAgentUnreachable:
		return outcome{failed: workflows.ErrorAgentUnreachable}, nil
	case invocations.OutcomeRefused:
		// Its reply says why: a cap, or a chain of agents too long.
		reply, err := s.p.Chat.Message(a.owner, call.ReplyID)
		if err != nil && !Refused(err) {
			return outcome{}, err
		}
		if failed := unanswered(reply.Answer.Problem); failed != nil {
			return *failed, nil
		}
	}
	return outcome{failed: workflows.ErrorStepFailed}, nil
}

// AgentAnswered wakes the run whose step waits for the message p an agent
// that runs outside posted: the answer under its call's reply id, or a
// member's next message in the question's thread, or at the top of a
// direct conversation. Any other message, also a late answer, wakes
// nothing.
func (s *Service) AgentAnswered(ctx context.Context, p invocations.Posted) error {
	if p.Agent == (uuid.UUID{}) {
		return nil
	}
	kinds, err := s.p.Accounts.Kinds(ctx, []uuid.UUID{p.Agent})
	if err != nil || kinds[p.Agent] != identity.KindService {
		return err
	}
	call, ok, err := s.p.OutsideAgents.StepCallAnswered(ctx, p)
	if err != nil || !ok {
		return err
	}
	if call.Outcome == "" {
		if ok, err := s.answersOpen(ctx, call, p); err != nil || !ok {
			return err
		}
	}
	_, err = s.p.Store.WakeStep(ctx, call.MessageID, s.p.Now())
	return err
}

// answersOpen closes the member's open call as answered by the message p;
// false for one at the top of a channel, which answers nothing.
func (s *Service) answersOpen(ctx context.Context, call invocations.Invocation, p invocations.Posted) (bool, error) {
	if p.Thread == (uuid.UUID{}) {
		if direct, err := s.direct(ctx, call); err != nil || !direct {
			return false, err
		}
	}
	return true, s.p.OutsideAgents.AnswerStepCall(ctx, call.ID, p.Message)
}

// direct reports whether a call was made in a direct conversation, where
// an agent answers without a thread.
func (s *Service) direct(ctx context.Context, call invocations.Invocation) (bool, error) {
	p, failed, err := s.principal(ctx, call.AskerID)
	if err != nil || failed != nil {
		return false, err
	}
	c, err := s.p.Chat.Channel(identity.WithPrincipal(ctx, p), call.ChannelID)
	if Refused(err) {
		return false, nil
	}
	return c.Kind == chat.KindDirect, err
}
