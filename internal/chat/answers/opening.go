// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answers

import (
	"cmp"
	"context"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Open asks the invocations port (chat.Kernel.Invoke) about each agent
// asked asks, in the transaction of m or of asking again (Ask), at the
// time at, for the author's access a, and acts on its answer: an
// admitted assistant gets its queued reply and job; a refused agent a
// reply closed at once with the problem, so the message posts all the
// same and the asker sees why; an agent not asked gets its notice, if
// any, as today. An admitted external agent gets no reply here: nothing
// the previous release reads as an open answer (AnswersIn), so a
// rollback widens no access (ADR 0040). It returns the replies and the
// further notices. A mention is answered in the thread of m; a direct
// conversation with the assistant is answered where m is, in the
// conversation or in m's thread, as a person answers there.
func Open(
	ctx context.Context, k chat.Kernel, tx chat.Store, events *chat.Events, a chat.Access, m chat.Message, asked Asked, at time.Time,
) ([]chat.Message, []chat.NotAsked, error) {
	o := opening{k: k, tx: tx, events: events, a: a, m: m, by: asked.By, run: asked.Run, at: at, root: cmp.Or(m.ThreadRootID, m.ID)}
	if asked.By == chat.AskedByDirect {
		o.root = m.ThreadRootID
	}
	// The step's agent first: the port has steps wait for each other
	// before it reads the rules that agents without membership are asked by,
	// so no two messages wait on each other.
	if asked.Step != nil {
		if err := o.step(ctx, *asked.Step); err != nil {
			return nil, nil, err
		}
	}
	for _, id := range asked.Ask {
		notice, visiting := asked.Visiting[id]
		if err := o.assistant(ctx, id, !visiting, notice); err != nil {
			return nil, nil, err
		}
	}
	for _, id := range asked.External {
		reply, in, err := o.invoke(ctx, id, identity.KindService, false)
		if err != nil {
			return nil, nil, err
		}
		if in.Problem != "" && !in.NotAsked {
			o.replies = append(o.replies, reply)
		}
	}
	return o.replies, o.notAsked, nil
}

// opening is one Open: the message, its transaction and what it opened.
type opening struct {
	k        chat.Kernel
	tx       chat.Store
	events   *chat.Events
	a        chat.Access
	m        chat.Message
	by       chat.Asking
	run      chat.WorkflowRun
	at       time.Time
	root     uuid.UUID
	replies  []chat.Message
	notAsked []chat.NotAsked
}

// assistant opens the answer of the assistant id, a member or not, and
// enqueues its job once the port admitted it; notice is what its author
// hears when the port does not ask it.
func (o *opening) assistant(ctx context.Context, id uuid.UUID, member bool, notice *chat.NotAsked) error {
	reply, in, err := o.invoke(ctx, id, identity.KindAssistant, member)
	switch {
	case err != nil:
		return err
	case in.NotAsked:
		if notice != nil {
			o.notAsked = append(o.notAsked, *notice)
		}
		return nil
	}
	o.replies = append(o.replies, reply)
	if !in.Admitted() {
		return nil
	}
	job := chat.AnswerJob{
		ReplyID: reply.ID, MessageID: o.m.ID, ChannelID: o.m.ChannelID, ThreadRootID: reply.ThreadRootID,
		AssistantID: id, RequestedBy: o.m.AuthorID, KeyID: askerKey(ctx, o.m.AuthorID), Asked: o.by, AgentDepth: o.m.AgentDepth,
		Run: o.run,
	}
	if err := o.tx.EnqueueAnswer(ctx, job); err != nil {
		return fmt.Errorf("enqueue answer: %w", err)
	}
	return nil
}

// invoke asks the port about the agent id and stores its reply: queued
// for an admitted assistant, closed with the problem for a refused agent,
// none for an external one admitted or any agent not asked.
func (o *opening) invoke(ctx context.Context, id uuid.UUID, kind identity.Kind, member bool) (chat.Message, chat.Invoked, error) {
	reply := o.reply(id)
	// Only the author's own access tells what the asker is and reads: an
	// observer's answer (another caller) knows nothing of the author, so
	// it says no member, no guest and ids only. The port decides that
	// observer, a member, before it reads the asker; chat.Invoke stays
	// true all the same.
	asking := o.a.Caller.UserID == o.m.AuthorID
	members, err := chat.MembersFor(ctx, o.tx, o.m.ChannelID, member)
	if err != nil {
		return reply, chat.Invoked{}, err
	}
	in, err := o.k.Invoke(ctx, chat.Invoke{
		AgentID: id, AgentKind: kind, Member: member, Channel: o.a.Channel, Message: o.m, ReplyID: reply.ID,
		AskerID: o.m.AuthorID, AskerGuest: asking && o.a.Caller.Guest(), AskerMember: asking && o.a.Joined(), AskerReads: o.askerReads(), Asked: o.by,
		Members: members,
	})
	if err != nil || in.NotAsked || in.Admitted() && kind != identity.KindAssistant {
		return reply, in, err
	}
	reply, err = o.open(ctx, reply, in)
	return reply, in, err
}

// reply is the reply of the agent id to o.m, queued.
func (o *opening) reply(id uuid.UUID) chat.Message {
	return chat.Message{
		ID: uuid.NewV7(), ChannelID: o.m.ChannelID, AuthorID: id, CreatedAt: o.at,
		ThreadRootID: o.root, Answer: chat.Answer{State: chat.AnswerQueued, For: o.m.AuthorID, To: o.m.ID, WorkflowRun: o.m.Answer.WorkflowRun},
	}
}

// open stores reply, closed at once with the problem the port refused it
// for (in).
func (o *opening) open(ctx context.Context, reply chat.Message, in chat.Invoked) (chat.Message, error) {
	if !in.Admitted() {
		reply.Answer.State, reply.Answer.Problem, reply.Answer.ClosedAt = chat.AnswerFailed, in.Problem, o.at
	}
	// A member's invocation has no grant; one without membership shows
	// what it reads beside its reply.
	reply.ReadGrant = in.Invocation.Grant
	if err := o.tx.InsertMessage(ctx, reply); err != nil {
		return reply, err
	}
	o.events.Add(chat.MessageEvent(chat.MessagePosted, reply))
	return reply, nil
}

// askerReads is what the author of o.m reads of the conversation, as
// the caller who posts it (chat.AskerReadsOf); nothing but ids for
// anyone else.
func (o *opening) askerReads() chat.Grant {
	p := o.a.Caller
	return chat.AskerReadsOf(p, p.UserID == o.m.AuthorID && o.a.Joined(), o.a.Channel.ID)
}
