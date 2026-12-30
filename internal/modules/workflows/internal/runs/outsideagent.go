// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

// An agent step that asks an agent that runs outside
// (docs/explanation/workflows.md, "An agent that runs outside"): the step
// posts its instruction as a message that mentions the agent and waits for
// the call it opened (invocations' stepcalls) to be answered.

import (
	"cmp"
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

// outsideAnswer asks once and reads how the call stands.
func (s *Service) outsideAnswer(ctx context.Context, a act, agent uuid.UUID) (outcome, error) {
	active, err := s.p.Accounts.ActiveOf(ctx, []uuid.UUID{agent})
	if err != nil {
		return outcome{}, err
	}
	// An upkeep reads the channel with an assistant's tools: its own
	// instruction goes to no agent outside.
	if len(active) == 0 || a.w.BuiltIn != "" {
		return outcome{failed: workflows.ErrorAgentLost, lost: true}, nil
	}
	deadline := outsideDeadline(a)
	call, out, err := s.stepCall(ctx, a, agent, deadline)
	if err != nil || out != nil {
		return deref(out), err
	}
	if call.Outcome == "" && call.Member {
		if there, err := s.memberThere(ctx, agent, call.ChannelID); err != nil || !there {
			return outcome{failed: workflows.ErrorAgentNotMember, lost: true}, err
		}
	}
	return s.outsideCall(a, call, deadline)
}

// stepCall is the step's call, whose id is the step's effect id: the one it
// has, else the one its question opens. Once there is a call the step goes
// on from it alone: its question is never posted again, also when the
// message is gone (retention, an erasure). An outcome instead when the
// step fails, or asks again soon.
func (s *Service) stepCall(ctx context.Context, a act, agent uuid.UUID, deadline time.Time) (invocations.Invocation, *outcome, error) {
	call, asked, err := s.p.OutsideAgents.StepCall(ctx, a.claim.EffectID)
	if err != nil {
		return call, nil, err
	}
	if asked && call.Outcome != "" {
		return call, nil, nil // it ended: what became of its place since changes nothing
	}
	if asked {
		failed, err := s.stillAsks(ctx, a, call)
		return call, failed, err
	}
	call, failed, err := s.askThere(ctx, a, agent, deadline)
	switch {
	case !errors.Is(err, chat.ErrAgentBusy):
		return call, failed, err
	case !a.now.Before(deadline):
		return call, &outcome{failed: workflows.ErrorAgentTimedOut}, nil
	}
	return call, &outcome{waitUntil: a.now.Add(askSoon), values: map[string]string{}}, nil
}

// askThere posts the instruction, mentioning the agent, as a post does, and
// returns the call it opened. The invocations rules decide whether the
// workflow's owner may ask the agent there, a member or not, as for a
// mention of theirs. The message gets its id as it is posted, so it stands
// below what was posted while the step waited to ask, and unread; the
// call's id, the step's effect, keeps two jobs to one question: the
// second's message goes with the call it could not open.
func (s *Service) askThere(ctx context.Context, a act, agent uuid.UUID, deadline time.Time) (invocations.Invocation, *outcome, error) {
	asker, err := identity.PrincipalFrom(a.owner)
	if err != nil {
		return invocations.Invocation{}, nil, err
	}
	text, err := s.question(a, agent)
	if err != nil {
		return invocations.Invocation{}, nil, err
	}
	if utf8.RuneCountInString(text) > chat.MaxMarkdown {
		return invocations.Invocation{}, &outcome{failed: workflows.ErrorInputTooLong}, nil
	}
	ask := chat.AgentAsk{CallID: a.claim.EffectID, AgentID: agent, Asker: asker, Until: deadline}
	failed, refused := s.askAt(ctx, a, text, ask)
	call, asked, err := s.p.OutsideAgents.StepCall(ctx, a.claim.EffectID)
	if err != nil || asked { // also by another job, before this one
		return call, nil, err
	}
	if refused == nil && failed == nil {
		failed = &outcome{failed: workflows.ErrorStepFailed}
	}
	return call, failed, refused
}

// askAt posts the question in the step's thread, or, where the answer there
// could be another question's, at the top, whose thread is its own;
// chat.ErrAgentBusy when the top is taken too, in a direct conversation,
// or the owner may only reply there.
func (s *Service) askAt(ctx context.Context, a act, text string, ask chat.AgentAsk) (*outcome, error) {
	post := func() (posted, *outcome, error) {
		return s.postText(ctx, a, func() (string, error) { return text, nil }, func(m *chat.NewMessage) {
			m.ID, m.Asks = uuid.UUID{}, &ask // chat gives the id as it stores it
		})
	}
	p, failed, err := post()
	if !errors.Is(err, chat.ErrAgentBusy) {
		return failed, err
	}
	busy := err
	if _, failed, err := s.ownerCanPost(a, p.place, chat.NewMessage{Markdown: text}); err != nil || failed != nil {
		return nil, cmp.Or(err, busy)
	}
	a.top = true
	_, failed, err = post()
	return failed, err
}

// stillAsks fails a step whose owner may no longer post where it asked, as
// a post would, or whose question a person deleted. A question or a
// thread that is gone fails nothing: the agent has the call.
func (s *Service) stillAsks(ctx context.Context, a act, call invocations.Invocation) (*outcome, error) {
	failed, err := s.ownerWorksIn(a, call.ChannelID)
	if err != nil {
		return nil, err
	}
	if failed == nil {
		err = s.p.Chat.CanPost(a.owner, call.ChannelID, chat.NewMessage{ThreadRootID: call.ThreadRootID})
		if err != nil && !Refused(err) {
			return nil, err
		}
		if err != nil && !errors.Is(err, chat.ErrNoThread) {
			failed = placeLost()
		}
	}
	if failed != nil {
		s.leave(ctx, a.w.AccountID, call.ChannelID)
		return failed, nil
	}
	m, err := s.p.Chat.Message(a.owner, call.MessageID)
	if err != nil && !Refused(err) {
		return nil, err
	}
	if err == nil && m.Deleted() {
		return &outcome{failed: workflows.ErrorStepFailed}, nil
	}
	return nil, nil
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

// question is the message that asks agent: its owner's instruction, where
// each reference says that its value is below or that there is none, and
// the values apart from it as material, as a hosted agent gets them
// (material): others wrote them, and in the instruction the agent would
// take them for the owner's words. A person is their id.
func (s *Service) question(a act, agent uuid.UUID) (string, error) {
	instruction, _ := a.step.Fields["instruction"].(string)
	resolve, values := s.resolver(a), map[string]string{}
	asks, err := engine.Fill(instruction, func(ref string) (string, bool, error) {
		v, ok, err := resolve(ref)
		typed := ref == "trigger.text" && a.prog.TriggerKind() == "command"
		if err != nil || !ok || v == "" {
			return stepask.Without(ref, typed), true, err
		}
		values[ref] = v
		return stepask.Below(ref, typed), true, nil
	})
	if err != nil {
		return "", err
	}
	return stepask.Text(agent, asks, values)
}

// outsideCall is how the step stands with its call: answered, it gives the
// answer's message, whose text a later step reads through chat; open, it
// waits until its deadline and then fails as agentTimedOut; ended otherwise,
// it fails with why. A question at the top starts the run's thread there,
// where it has none, not even the one its command was typed in (its first
// message may be gone).
func (s *Service) outsideCall(a act, call invocations.Invocation, deadline time.Time) (outcome, error) {
	values := map[string]string{}
	noteShown(a, call.ChannelID, values)
	thread := runThread(call.ChannelID)
	_, started := a.r.Data[thread]
	if !started && call.ThreadRootID == (uuid.UUID{}) && threadMode(a.step) == "run" && !s.commandThreadStands(a, call.ChannelID) {
		values[thread] = call.MessageID.String()
	}
	switch call.Outcome {
	case invocations.OutcomeAnswered:
		answer := call.Answer().String()
		values["steps."+a.step.ID+".message"] = answer
		return outcome{values: values, acted: acted(a, call.ChannelID, map[string]string{
			"messageId": call.MessageID.String(), "answerId": answer, "agentId": call.AgentID.String(),
		})}, nil
	case "":
		if !a.now.Before(deadline) {
			return outcome{failed: workflows.ErrorAgentTimedOut}, nil
		}
		until := a.now.Add(lookAgain)
		if until.After(deadline) {
			until = deadline
		}
		return outcome{waitUntil: until, values: values}, nil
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
