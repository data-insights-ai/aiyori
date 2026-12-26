// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

// An agent step that asks an agent that runs outside
// (docs/explanation/workflows.md, "An agent that runs outside"): the step
// posts its instruction as a message that mentions the agent and waits for
// the call it opened (invocations' stepcalls) to be answered.

import (
	"context"
	"errors"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/stepask"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// lookAgain is how often a step that waits for an agent outside looks
// whether its call ended without an answer (its webhook never took it, its
// owner left) or the agent left the place, which posts nothing that could
// wake it.
const lookAgain = 10 * time.Minute

// askSoon is how long a step waits to ask an agent whose answer another
// question in the same direct conversation waits for.
const askSoon = time.Minute

// OutsideAgents are the calls agent steps make of agents that run
// outside; the invocations module answers it.
type OutsideAgents interface {
	// StepCall is the call of a step by its effect; false for none.
	StepCall(ctx context.Context, id uuid.UUID) (invocations.Invocation, bool, error)
	// StepQuestions are the messages that asked the calls ids, by call, for
	// the run's history.
	StepQuestions(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]uuid.UUID, error)
	// StepCallAnswered is the call the message p answers or answered; false
	// for none.
	StepCallAnswered(ctx context.Context, p invocations.Posted) (invocations.Invocation, bool, error)
	// AnswerStepCall closes an open call as answered by reply; false when
	// it closed meanwhile.
	AnswerStepCall(ctx context.Context, id, reply uuid.UUID) (bool, error)
	// EndStepCall closes a step's call, and says whether there is one.
	EndStepCall(ctx context.Context, id uuid.UUID, outcome invocations.Outcome) (bool, error)
}

// noOutsideAgents is a core without the invocations module (tests): no
// call was made.
type noOutsideAgents struct{}

func (noOutsideAgents) StepCall(context.Context, uuid.UUID) (invocations.Invocation, bool, error) {
	return invocations.Invocation{}, false, nil
}

func (noOutsideAgents) StepQuestions(context.Context, []uuid.UUID) (map[uuid.UUID]uuid.UUID, error) {
	return nil, nil
}

func (noOutsideAgents) StepCallAnswered(context.Context, invocations.Posted) (invocations.Invocation, bool, error) {
	return invocations.Invocation{}, false, nil
}

func (noOutsideAgents) AnswerStepCall(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
	return false, nil
}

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

// outsideAnswer asks once and reads how the call stands, whose id is the
// step's effect id. The question's own id is another (questionID).
func (s *Service) outsideAnswer(ctx context.Context, a act, agent uuid.UUID) (outcome, error) {
	lost := outcome{failed: workflows.ErrorAgentLost, lost: true}
	active, err := s.p.Accounts.ActiveOf(ctx, []uuid.UUID{agent})
	if err != nil {
		return outcome{}, err
	}
	// An upkeep reads the channel with an assistant's tools: its own
	// instruction goes to no agent outside.
	if len(active) == 0 || a.w.BuiltIn != "" {
		return lost, nil
	}
	a.question = questionID(a.claim.EffectID, agent)
	deadline := outsideDeadline(a)
	p, failed, err := s.askThere(ctx, a, agent, deadline)
	if errors.Is(err, chat.ErrAgentBusy) {
		if !a.now.Before(deadline) {
			return outcome{failed: workflows.ErrorAgentTimedOut}, nil
		}
		return outcome{waitUntil: a.now.Add(askSoon), values: map[string]string{}}, nil
	}
	if err != nil || failed != nil {
		return deref(failed), err
	}
	// The answer is the step's message, not the question.
	delete(p.values, "steps."+a.step.ID+".message")
	if p.m.Deleted() {
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	call, asked, err := s.p.OutsideAgents.StepCall(ctx, a.claim.EffectID)
	if err != nil {
		return outcome{}, err
	}
	if !asked {
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	if call.Outcome == "" && call.Member {
		if there, err := s.memberThere(ctx, agent, p.place); err != nil || !there {
			return lost, err
		}
	}
	return s.outsideCall(a, p, call, deadline)
}

// questionID is the id of the message that asks agent: not the step's
// effect id, under which a release before this one looks for the answer
// and would take the question for it. It is a UUIDv7 of the effect's time,
// as a conversation orders its messages by id.
func questionID(effect, agent uuid.UUID) uuid.UUID {
	id := notify.DerivedID(effect, "workflows.agentQuestion", agent)
	copy(id[:6], effect[:6])
	id[6] = id[6]&0x0f | 0x70
	return id
}

// askThere posts the instruction once, mentioning the agent, as a post
// does. The invocations rules decide whether the workflow's owner may ask
// the agent there, a member or not, as for a mention of theirs. In a
// thread where the answer could be another question's it is asked at the
// top instead, whose thread is its own; chat.ErrAgentBusy when the top is
// taken too, in a direct conversation.
func (s *Service) askThere(ctx context.Context, a act, agent uuid.UUID, deadline time.Time) (posted, *outcome, error) {
	asker, err := identity.PrincipalFrom(a.owner)
	if err != nil {
		return posted{}, nil, err
	}
	_, asked, err := s.p.OutsideAgents.StepCall(ctx, a.claim.EffectID)
	if err != nil {
		return posted{}, nil, err
	}
	text := "?" // stands for the question posted already, whatever its values say now
	if !asked {
		if text, err = s.question(a, agent); err != nil {
			return posted{}, nil, err
		}
	}
	if utf8.RuneCountInString(text) > chat.MaxMarkdown {
		return posted{}, &outcome{failed: workflows.ErrorInputTooLong}, nil
	}
	ask := func(top bool) (posted, *outcome, error) {
		return s.postText(ctx, a, func() (string, error) { return text, nil }, func(m *chat.NewMessage) {
			m.Asks = &chat.AgentAsk{CallID: a.claim.EffectID, AgentID: agent, Asker: asker, Until: deadline}
			if top {
				m.ThreadRootID = uuid.UUID{}
			}
		})
	}
	p, failed, err := ask(false)
	if !errors.Is(err, chat.ErrAgentBusy) {
		return p, failed, err
	}
	p, failed, err = ask(true)
	if _, started := a.r.Data[runThread(p.place)]; started {
		delete(p.values, runThread(p.place)) // the run's thread stays the one it has
	}
	return p, failed, err
}

// memberThere reports whether the agent is still a member of the place.
func (s *Service) memberThere(ctx context.Context, agent, place uuid.UUID) (bool, error) {
	p, err := s.p.Accounts.PrincipalOf(ctx, agent, uuid.UUID{})
	if err == nil {
		var c chat.ChannelView
		c, err = s.p.Chat.Channel(identity.WithPrincipal(ctx, p), place)
		if err == nil {
			return c.Role != "", nil
		}
	}
	if Refused(err) {
		return false, nil
	}
	return false, err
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
	for {
		call, ok, err := s.p.OutsideAgents.StepCallAnswered(ctx, p)
		if err != nil || !ok {
			return err
		}
		if call.Outcome == "" {
			closed, answers, err := s.answersOpen(ctx, call, p)
			if err != nil || !answers {
				return err
			}
			if !closed {
				continue // another closed it: the message may answer, or have answered, another call
			}
		}
		_, err = s.p.Store.WakeStep(ctx, call.ID, s.p.Now())
		return err
	}
}

// answersOpen closes the open call as answered by the message p, or says
// that another closed it first; it does not answer from the top of a
// channel, unless it is the call's reply.
func (s *Service) answersOpen(ctx context.Context, call invocations.Invocation, p invocations.Posted) (closed, answers bool, err error) {
	if p.Thread == (uuid.UUID{}) && p.Message != call.ReplyID {
		if direct, err := s.direct(ctx, call); err != nil || !direct {
			return false, false, err
		}
	}
	closed, err = s.p.OutsideAgents.AnswerStepCall(ctx, call.ID, p.Message)
	return closed, true, err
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
