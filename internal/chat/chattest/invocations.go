// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest

import (
	"context"
	"slices"
	"sync"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Invocations is the invocations module as chat's tests need it (the
// real one, internal/modules/invocations, decides by its own rules and
// tests them): every call is logged, a call past chat.MaxAgentDepth is
// refused as agentUnreachable, a member answers, and an assistant that
// is no member is admitted only in a direct conversation of people, for
// an asker who is a member and no guest, reading the conversation, as
// today. Channels admits one in a channel too, reading the thread;
// External admits an external agent with that grant; Refuse refuses every
// call without membership with that problem.
type Invocations struct {
	mu       sync.Mutex
	Channels bool
	External *chat.Grant
	Refuse   chat.AnswerProblem
	// Calls are the calls asked, Ended the answers their replies closed
	// with, by reply.
	Calls []chat.Invoke
	Ended map[uuid.UUID]chat.Answer
	open  []openInvocation
	// answers are the messages that answered a reply instead (AnsweredAs).
	answers map[uuid.UUID]uuid.UUID
}

type openInvocation struct {
	chat.Invocation
	hops int
}

// Invoke implements chat.Invocations.
func (f *Invocations) Invoke(_ context.Context, in chat.Invoke) (chat.Invoked, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, in)
	hops := in.Message.AgentDepth + 1
	if hops > chat.MaxAgentDepth {
		return chat.Invoked{Problem: chat.ProblemAgentUnreachable}, nil
	}
	inv := chat.Invocation{
		ID: uuid.NewV7(), AgentID: in.AgentID, ChannelID: in.Channel.ID, MessageID: in.Message.ID,
		ThreadRootID: in.Message.ThreadRootID, ReplyID: in.ReplyID,
	}
	if in.Member {
		f.open = append(f.open, openInvocation{inv, hops})
		return chat.Invoked{Invocation: inv}, nil
	}
	switch {
	case in.AskerGuest || !in.AskerMember || in.Channel.Encrypted:
		return chat.Invoked{NotAsked: true}, nil
	case f.Refuse != "":
		return chat.Invoked{Problem: f.Refuse}, nil
	case in.AgentKind == identity.KindService && f.External != nil:
		inv.Grant = *f.External
	case in.AgentKind != identity.KindAssistant:
		return chat.Invoked{NotAsked: true}, nil
	case in.Channel.Kind == chat.KindDirect:
		inv.Grant = chat.Grant{Reach: chat.ReachConversation}
	case f.Channels:
		inv.Grant = chat.Grant{Reach: chat.ReachThread}
	default:
		return chat.Invoked{NotAsked: true}, nil
	}
	// Never beyond what the asker reads.
	if reach := slices.Index(grantReaches, in.AskerReads.Reach); reach < slices.Index(grantReaches, inv.Grant.Reach) {
		inv.Grant.Reach = grantReaches[max(reach, 0)]
	}
	f.open = append(f.open, openInvocation{inv, hops})
	return chat.Invoked{Invocation: inv}, nil
}

// Opened adds an open invocation of an agent that is no member, as the
// module would have admitted it, for a test of what its grant reads.
func (f *Invocations) Opened(inv chat.Invocation) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.open = append(f.open, openInvocation{inv, 1})
}

// grantReaches are the grants' grantReaches, from the least.
var grantReaches = []chat.Reach{chat.ReachIDs, chat.ReachMessage, chat.ReachThread, chat.ReachConversation}

// Open implements chat.Invocations: the agent's open invocations without
// membership there.
func (f *Invocations) Open(_ context.Context, agentID, channelID uuid.UUID) ([]chat.Invocation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []chat.Invocation
	for _, i := range f.open {
		if i.AgentID == agentID && i.ChannelID == channelID && i.Grant.Reach != "" {
			out = append(out, i.Invocation)
		}
	}
	return out, nil
}

// Closed implements chat.Invocations.
func (f *Invocations) Closed(_ context.Context, replyID uuid.UUID, a chat.Answer) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Ended == nil {
		f.Ended = map[uuid.UUID]chat.Answer{}
	}
	f.Ended[replyID] = a
	f.open = slices.DeleteFunc(f.open, func(i openInvocation) bool { return i.ReplyID == replyID })
	return nil
}

// AnsweredAs implements chat.Invocations.
func (f *Invocations) AnsweredAs(ctx context.Context, agentID, channelID, replyID, message uuid.UUID) (uuid.UUID, error) {
	f.mu.Lock()
	by, answered := f.answers[replyID]
	open := slices.ContainsFunc(f.open, func(i openInvocation) bool {
		return i.AgentID == agentID && i.ChannelID == channelID && i.ReplyID == replyID
	})
	if open {
		if f.answers == nil {
			f.answers = map[uuid.UUID]uuid.UUID{}
		}
		f.answers[replyID] = message
	}
	f.mu.Unlock()
	switch {
	case answered:
		return by, nil
	case !open:
		return uuid.UUID{}, chat.ErrNoCall
	}
	if err := f.Closed(ctx, replyID, chat.Answer{State: chat.AnswerDone}); err != nil {
		return uuid.UUID{}, err
	}
	return message, f.Closed(ctx, message, chat.Answer{State: chat.AnswerDone})
}

// Depth implements chat.Invocations: 0 for a person's message, for an
// agent's the highest hops of its open invocations there, at least 1.
func (f *Invocations) Depth(_ context.Context, author uuid.UUID, kind identity.Kind, channelID uuid.UUID) (int, error) {
	if kind == identity.KindPerson {
		return 0, nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	d := 1
	for _, i := range f.open {
		if i.AgentID == author && i.ChannelID == channelID {
			d = max(d, i.hops)
		}
	}
	return d, nil
}
