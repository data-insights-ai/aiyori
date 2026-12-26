// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answers

import (
	"context"
	"errors"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// ByStep is asked with the agent a workflow's step asks with its message,
// which the text mentions: asked for the step, not as a mention too.
func (asked Asked) ByStep(ask *chat.AgentAsk) Asked {
	if ask == nil {
		return asked
	}
	asked.Step = ask
	asked.External = slices.DeleteFunc(slices.Clone(asked.External), func(id uuid.UUID) bool { return id == ask.AgentID })
	return asked
}

// step asks the invocations port about the agent a workflow's step asks
// with o.m, for the step's asker rather than the account that posts, as
// wake.Open asks a hosted one. A refusal without a problem posts nothing
// (chat.ErrAgentNotAsked), and neither does a place where another question
// waits for the agent (chat.ErrAgentBusy); one with a problem closes a reply, so the
// conversation shows why. An admitted agent gets no reply here, as any
// external one.
func (o *opening) step(ctx context.Context, ask chat.AgentAsk) error {
	member, err := o.member(ctx, ask.AgentID)
	if err != nil {
		return err
	}
	asker, err := o.member(ctx, ask.Asker.UserID)
	if err != nil {
		return err
	}
	members, err := chat.MembersFor(ctx, o.tx, o.m.ChannelID, member)
	if err != nil {
		return err
	}
	reply := o.reply(ask.AgentID)
	in, err := o.k.Invoke(ctx, chat.Invoke{
		CallID: ask.CallID, AgentID: ask.AgentID, AgentKind: identity.KindService, Member: member, Channel: o.a.Channel, Message: o.m, ReplyID: reply.ID,
		AskerID: ask.Asker.UserID, AskerGuest: ask.Asker.Guest(), AskerMember: asker,
		AskerReads: chat.AskerReadsOf(ask.Asker, asker, o.m.ChannelID), Asked: chat.AskedByWorkflow, Until: ask.Until, Members: members,
	})
	switch {
	case err != nil:
		return err
	case in.NotAsked:
		return chat.ErrAgentNotAsked
	case in.Admitted():
		return nil
	}
	if reply, err = o.open(ctx, reply, in); err == nil {
		o.replies = append(o.replies, reply)
	}
	return err
}

// member reports whether the account is a member of o.m's conversation,
// as the transaction reads it.
func (o *opening) member(ctx context.Context, id uuid.UUID) (bool, error) {
	_, err := o.tx.Member(ctx, o.m.ChannelID, id)
	if errors.Is(err, chat.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}
