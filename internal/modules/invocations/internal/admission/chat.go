// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package admission

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/calllog"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/grants"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/handles"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/revoke"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/runtime"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/stepcalls"
)

// The modules whose switch Chat asks (module.Core.On): an external agent
// needs integrations on, a hosted one in a channel the assistant module.
// Their names, not their packages: both need this module.
const (
	assistantModule    = "assistant"
	integrationsModule = "integrations"
)

// Chat is admission as chat's port (chat.Invocations): it admits and
// logs every agent a message or a wake asks, in that transaction, gives
// chat the open invocations an agent that is no member reads and writes
// by, closes them with their answers, and tells a message's depth.
type Chat struct {
	s *Service
	// on says whether a module is switched on (module.Core.On).
	on func(name string) bool
}

// NewChat is the port on s; on says whether a module is switched on.
func NewChat(s *Service, on func(name string) bool) Chat { return Chat{s: s, on: on} }

var _ chat.Invocations = Chat{}

// Invoke implements chat.Invocations: Admit decides on what chat and the
// module's rules say (the asker reads the conversation, as a member), the
// call is logged, and the refusal becomes what the asker sees: a module
// switched off or a chain too deep closes the reply as agentUnreachable,
// a cap as rateLimited, every other refusal asks the agent not at all (a
// mention of an agent that is no member, as before), and only an agent of
// runtime none goes unlogged, being no call.
func (c Chat) Invoke(ctx context.Context, in chat.Invoke) (chat.Invoked, error) {
	ask := c.ask(in)
	var host string
	if reach := c.reach(in); reach != nil {
		var none bool
		var err error
		if host, none, err = reach(ctx, in, &ask); err != nil || none {
			// None is no call: not asked and not logged, as before.
			return chat.Invoked{NotAsked: none}, err
		}
	}
	adm, err := c.s.Admit(ctx, ask)
	if err != nil {
		return chat.Invoked{}, err
	}
	now := c.s.p.Now()
	inv := calllog.Invocation{
		ID: callID(in), AgentID: in.AgentID, AskerID: in.AskerID, ChannelID: in.Channel.ID,
		MessageID: in.Message.ID, ThreadRootID: in.Message.ThreadRootID, ReplyID: in.ReplyID,
		Trigger: ask.Trigger, Hops: adm.Hops, Grant: adm.Grant, Runtime: ask.Runtime, Member: adm.Member, CreatedAt: now,
		Host: host,
	}
	var out chat.Invoked
	switch {
	case adm.Refused == RefusedNotInvocable:
		return chat.Invoked{NotAsked: true}, nil
	case !adm.Admitted():
		inv.Grant, inv.Outcome, inv.ClosedAt = grants.Grant{Reach: grants.IDs}, adm.Refused.Outcome(), now
		out = refusedAs(adm.Refused)
	case adm.Member:
		// A member reads as a member: the log says the conversation, its
		// reply names no grant (no "read: …" line).
		inv.Grant = grants.Grant{Reach: grants.Conversation}
		out = chat.Invoked{Invocation: chatInvocation(inv)}
		out.Invocation.Grant = chat.Grant{}
	default:
		out = chat.Invoked{Invocation: chatInvocation(inv)}
	}
	if err := c.s.p.Store.OpenInvocation(ctx, inv); err != nil {
		return chat.Invoked{}, fmt.Errorf("log the invocation: %w", err)
	}
	// An external call gets its read handle as it opens, in the message's
	// transaction, so every event that ends handles reaches it even
	// before its first envelope; the envelope hands out a new token of
	// it (Hand), never a handle of its own.
	if out.Admitted() && inv.Runtime == runtime.External && !inv.Member {
		if _, _, err := c.s.p.Handles.Issue(ctx, inv, in.Until); err != nil {
			return chat.Invoked{}, err
		}
	}
	return out, nil
}

// callID is the id a workflow's step gave its call, else a new one.
func callID(in chat.Invoke) uuid.UUID {
	if in.CallID != (uuid.UUID{}) {
		return in.CallID
	}
	return uuid.NewV7()
}

// reach is how in's agent is told apart before it is admitted: one that is
// no member (outside), and a member that runs outside and a workflow's step
// asks (stepMember); nil for any other member, which is reached as today.
func (c Chat) reach(in chat.Invoke) func(context.Context, chat.Invoke, *Ask) (string, bool, error) {
	switch {
	case !in.Member:
		return c.outside
	case in.AgentKind == identity.KindService:
		return c.stepMember
	}
	return nil
}

// stepMember fills in ask the runtime of a member that runs outside, and
// gives the host its webhook sends to; none for an account that is no
// agent, a workflow's own or a system's. It fails with chat.ErrAgentBusy
// where another question could take the answer, decided behind the lock of
// the steps that ask it, so two that ask at once see each other.
func (c Chat) stepMember(ctx context.Context, in chat.Invoke, ask *Ask) (string, bool, error) {
	d, err := c.s.p.Describe(ctx, in.AgentID, in.AgentKind)
	if err != nil || d.Party != identity.PartyAgent {
		return "", err == nil, err
	}
	ask.Runtime = d.Runtime
	if err := c.s.p.Store.LockStepCalls(ctx, in.AgentID); err != nil {
		return "", false, fmt.Errorf("lock the agent's calls: %w", err)
	}
	calls, err := c.s.p.Store.StepCalls(ctx, in.AgentID, c.s.p.Now().Add(-stepcalls.Kept))
	if err != nil {
		return "", false, fmt.Errorf("read the agent's calls: %w", err)
	}
	if stepcalls.Taken(calls, in.Channel.ID, in.Message.ThreadRootID, in.Channel.Kind == chat.KindDirect) {
		return "", false, chat.ErrAgentBusy
	}
	return d.Host, false, nil
}

// outside fills in ask what an agent that is no member is asked by: its
// runtime and the conversation's rules, read behind their shared lock so
// a revocation under way commits first and one after waits for this
// call's handle and ends it (revoke.RuleLock). It gives the host an
// external agent sends to, and none for an agent of runtime none.
func (c Chat) outside(ctx context.Context, in chat.Invoke, ask *Ask) (string, bool, error) {
	lock := revoke.RuleLock{Channel: in.Channel.ID, Agent: in.AgentID}
	if err := c.s.p.Store.LockRules(ctx, lock); err != nil {
		return "", false, fmt.Errorf("lock the conversation's rules: %w", err)
	}
	d, err := c.s.p.Describe(ctx, in.AgentID, in.AgentKind)
	if err != nil || d.Runtime == runtime.None {
		return "", err == nil, err
	}
	ask.Runtime = d.Runtime
	return d.Host, false, c.s.conversation(ctx, in.Channel.ID, in.AgentID, in.Members, d, ask)
}

// conversation fills in what ask needs of the conversation channel for an
// agent described by d that is no member there: the switches, the
// channel's policy and the yeses to it; the people in it, whether a
// guest is among them, who reads no more than the conversation, and
// whether the owner of a person's external agent is, who then reads it
// as a member. members are what chat read in the message's transaction
// (chat.Invoke.Members). Without identity's people it fails, so no grant
// is decided without them.
func (s *Service) conversation(ctx context.Context, channel, agent uuid.UUID, members []uuid.UUID, d runtime.Described, ask *Ask) error {
	if s.p.People == nil {
		return errors.New("invocations: built without identity's people")
	}
	rules, err := s.p.Store.Rules(ctx, channel, agent)
	if err != nil {
		return fmt.Errorf("read the conversation's rules: %w", err)
	}
	ask.Workspace, ask.SwitchedOff, ask.Policy, ask.Yeses = rules.Workspace, rules.SwitchedOff, rules.Policy, rules.Yeses
	if ask.Members, err = s.p.People.PeopleOf(ctx, members); err != nil {
		return fmt.Errorf("read the conversation's people: %w", err)
	}
	guests, err := s.p.People.Guests(ctx, members)
	if err != nil {
		return fmt.Errorf("read the conversation's guests: %w", err)
	}
	// A member reads the whole conversation and its documents: what the
	// owner as a member caps a grant at. A guest reads the conversation
	// of its channel, but no documents: no operation that reads them is
	// open to a guest (docs/explanation/guests.md).
	member := grants.Grant{Reach: grants.Conversation, Documents: true}
	ask.GuestMember, ask.GuestReads = len(guests) > 0, grants.Grant{Reach: grants.Conversation}
	ask.PersonsAgent = d.Owner != runtime.Nobody
	if ask.PersonsAgent && slices.Contains(members, d.Owner) {
		ask.OwnerMember, ask.OwnerReads = true, member
	}
	// Who the owner lets ask it; a wake no person asked (AskerID nil) is
	// never the owner's.
	ask.Askers = d.Askers
	ask.AskerOwner = ask.PersonsAgent && ask.AskerID != (uuid.UUID{}) && ask.AskerID == d.Owner
	return nil
}

// ask is what Admit decides on for in, but the conversation's rules.
func (c Chat) ask(in chat.Invoke) Ask {
	ch := in.Channel
	return Ask{
		Runtime: runtime.Of(runtime.Account{Kind: in.AgentKind}), AgentMember: in.Member, Kind: kindOf(ch), Encrypted: ch.Encrypted,
		AskerGuest: in.AskerGuest, AskerMember: in.AskerMember, AssistantsOff: ch.AssistantMode == chat.AssistantOff,
		AssistantOff: !c.on(assistantModule), IntegrationsOff: !c.on(integrationsModule),
		// What chat says the asker reads; the owner's and a guest's caps come
		// from the conversation (Service.conversation).
		AskerReads: grants.Grant{Reach: grants.Reach(in.AskerReads.Reach), Documents: in.AskerReads.Documents},
		Trigger:    triggerOf(in.Asked), AskerID: in.AskerID, AgentID: in.AgentID, ChannelID: ch.ID, Depth: in.Message.AgentDepth,
	}
}

// refusedAs is what chat makes of a refusal: the reply closes with
// agentUnreachable for a module switched off or a chain too deep, with
// rateLimited for a cap; any other refusal does not ask the agent.
func refusedAs(r Refusal) chat.Invoked {
	switch {
	case r.Outcome() == calllog.OutcomeAgentUnreachable, r == RefusedTooDeep:
		return chat.Invoked{Problem: chat.ProblemAgentUnreachable}
	case r == RefusedCapped:
		return chat.Invoked{Problem: chat.ProblemRateLimited}
	default:
		return chat.Invoked{NotAsked: true}
	}
}

// kindOf is the conversation's kind as Admit tells them apart: a direct
// conversation of more than two is a group.
func kindOf(c chat.Channel) grants.Kind {
	switch {
	case c.Kind != chat.KindDirect:
		return grants.Channel
	case len(c.DirectMembers()) > 2:
		return grants.Group
	default:
		return grants.Direct
	}
}

// triggerOf is the trigger of how a message or a wake asked.
func triggerOf(a chat.Asking) calllog.Trigger {
	if a == "" {
		return calllog.TriggerMention
	}
	return calllog.Trigger(a)
}

// chatInvocation is inv as chat checks it.
func chatInvocation(inv calllog.Invocation) chat.Invocation {
	return chat.Invocation{
		ID: inv.ID, AgentID: inv.AgentID, ChannelID: inv.ChannelID, MessageID: inv.MessageID, ThreadRootID: inv.ThreadRootID,
		ReplyID: inv.ReplyID, Grant: chat.Grant{Reach: chat.Reach(inv.Grant.Reach), Documents: inv.Grant.Documents},
	}
}

// Open implements chat.Invocations: the agent's open invocations in the
// channel without membership, each with its grant; an external one only
// while the call presents its live read handle (Presented), so its key
// alone reads nothing where the agent is no member.
func (c Chat) Open(ctx context.Context, agentID, channelID uuid.UUID) ([]chat.Invocation, error) {
	open, err := c.s.p.Store.OpenWithoutMembership(ctx, agentID, channelID)
	if err != nil {
		return nil, err
	}
	var presented *calllog.Invocation
	if slices.ContainsFunc(open, func(i calllog.Invocation) bool { return i.Runtime == runtime.External }) {
		if presented, err = c.s.p.Handles.Presented(ctx); err != nil {
			return nil, err
		}
	}
	out := make([]chat.Invocation, 0, len(open))
	for _, inv := range open {
		if inv.Runtime == runtime.External && (presented == nil || presented.ID != inv.ID) {
			continue
		}
		out = append(out, chatInvocation(inv))
	}
	return out, nil
}

// Closed implements chat.Invocations: the invocation of the reply closes
// with its answer's outcome, and its read handle ends, in the answer's
// transaction.
func (c Chat) Closed(ctx context.Context, replyID uuid.UUID, a chat.Answer) error {
	return c.s.p.Handles.CloseReply(ctx, replyID, outcomeOf(a))
}

// AnsweredAs implements chat.Invocations: a step's call of a member, or a
// call from before the agent became one, names the message as its answer.
func (c Chat) AnsweredAs(ctx context.Context, agentID, channelID, replyID, message uuid.UUID) (uuid.UUID, error) {
	calls, err := c.s.p.Store.OpenWithoutMembership(ctx, agentID, channelID)
	if err != nil {
		return uuid.UUID{}, err
	}
	now := c.s.p.Now()
	since := now.Add(-stepcalls.Kept)
	steps, err := c.s.p.Store.StepCalls(ctx, agentID, since)
	if err != nil {
		return uuid.UUID{}, err
	}
	calls = append(calls, steps...)
	// A hosted agent answers through chat's answers. A member that runs
	// outside may have no runtime: it is asked without the opt-in.
	i := slices.IndexFunc(calls, func(inv calllog.Invocation) bool {
		return inv.ReplyID == replyID && inv.ChannelID == channelID && inv.Outcome == "" && inv.Runtime != runtime.Hosted
	})
	if i >= 0 {
		ok, err := c.s.p.Store.AnswerStepCall(ctx, calls[i].ID, message, now)
		if err != nil {
			return uuid.UUID{}, err
		}
		if ok {
			_, err = c.s.p.Store.EndHandles(ctx, handles.Scope{Invocation: calls[i].ID}, handles.ReplyClosed, now)
			return message, err
		}
		// It closed meanwhile, perhaps with this answer sent twice at once.
	}
	answer, err := c.s.p.Store.AnswerTo(ctx, agentID, channelID, replyID, since)
	if err == nil && answer == (uuid.UUID{}) {
		err = chat.ErrNoCall
	}
	return answer, err
}

// outcomeOf is how an answer that closed ends its invocation.
func outcomeOf(a chat.Answer) calllog.Outcome {
	switch {
	case a.State == chat.AnswerDone:
		return calllog.OutcomeAnswered
	case a.Problem == chat.ProblemCanceled, a.Problem == chat.ProblemTakenOver:
		return calllog.OutcomeStopped
	case a.Problem == chat.ProblemTimedOut:
		return calllog.OutcomeTimedOut
	case a.Problem == chat.ProblemAgentUnreachable:
		return calllog.OutcomeAgentUnreachable
	default:
		return calllog.OutcomeFailed
	}
}

// Depth implements chat.Invocations (MessageDepth).
func (c Chat) Depth(ctx context.Context, author uuid.UUID, kind identity.Kind, channelID uuid.UUID) (int, error) {
	return c.s.MessageDepth(ctx, author, kind != identity.KindPerson, channelID)
}
