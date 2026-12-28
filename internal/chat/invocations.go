// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Reach is how much of a conversation an invocation's grant reads
// (docs/explanation/agents.md, "The context grant").
type Reach string

// The reaches, from the least.
const (
	ReachIDs          Reach = "ids"
	ReachMessage      Reach = "message"
	ReachThread       Reach = "thread"
	ReachConversation Reach = "conversation"
)

// Grant is what one invocation may read: its reach, and the documents of
// what it reaches when Documents is set.
type Grant struct {
	Reach     Reach
	Documents bool
}

// Invocation is an open call of an agent that is no member of the
// conversation (ADR 0040), as chat checks it: who asked it by which
// message, the reply it writes and what its grant reads.
type Invocation struct {
	ID, AgentID, ChannelID uuid.UUID
	// MessageID is the message that asked; ThreadRootID its thread's
	// first message, zero for a message in the conversation.
	MessageID, ThreadRootID uuid.UUID
	ReplyID                 uuid.UUID
	Grant                   Grant
}

// Reads reports whether the grant reads m: its own reply always, and
// nothing after the message that asked, or for a wake no message asked
// (a follow-up) nothing after its reply, which the wake opened. Up to
// it, ids read no message, a message grant the message, a thread grant
// the thread's first message and replies (none without a thread), a
// conversation grant every message.
func (i Invocation) Reads(m Message) bool {
	switch {
	case m.ChannelID != i.ChannelID:
		return false
	case m.ID == i.ReplyID:
		return true
	case m.ID.Compare(cmp.Or(i.MessageID, i.ReplyID)) > 0:
		return false
	}
	switch i.Grant.Reach {
	case ReachMessage:
		return m.ID == i.MessageID
	case ReachThread:
		root := cmp.Or(i.ThreadRootID, i.MessageID)
		return root != (uuid.UUID{}) && (m.ID == root || m.ThreadRootID == root)
	case ReachConversation:
		return true
	default:
		return false
	}
}

// ReadBounds is what a caller's invocations read in one channel, as a
// store's query filters by it (Access.Bounds): the messages read alone
// (replies, message grants), threads up to a message, and the whole
// conversation up to a message, zero for none. A message is read when
// any of them reads it, as by Invocation.Reads.
type ReadBounds struct {
	Messages []uuid.UUID
	Threads  []ThreadBound
	UpTo     uuid.UUID
}

// ThreadBound is a thread, by its first message, read up to and with
// UpTo.
type ThreadBound struct{ Root, UpTo uuid.UUID }

// Span is the first and the last id a message b reads can have, so a
// query looks at no other; the first after the last when it reads none.
func (b ReadBounds) Span() (from, to uuid.UUID) {
	from = uuid.Max()
	reads := func(first, last uuid.UUID) {
		if first.Compare(from) < 0 {
			from = first
		}
		if last.Compare(to) > 0 {
			to = last
		}
	}
	for _, id := range b.Messages {
		reads(id, id)
	}
	for _, t := range b.Threads {
		reads(t.Root, t.UpTo)
	}
	if b.UpTo != (uuid.UUID{}) {
		reads(uuid.UUID{}, b.UpTo)
	}
	return from, to
}

// Reads reports whether b reads m, as the stores' queries filter.
func (b ReadBounds) Reads(m Message) bool {
	switch {
	case slices.Contains(b.Messages, m.ID):
		return true
	case b.UpTo != (uuid.UUID{}) && m.ID.Compare(b.UpTo) <= 0:
		return true
	}
	return slices.ContainsFunc(b.Threads, func(t ThreadBound) bool {
		return (m.ID == t.Root || m.ThreadRootID == t.Root) && m.ID.Compare(t.UpTo) <= 0
	})
}

// CanRead: members read the whole channel, and everyone signed in but a
// guest reads public channels (docs/explanation/guests.md), unless the call presents an
// invocation's read handle (identity.Principal.ReadsPublic). An agent
// that is no member reads only what its invocations' grants read, never
// past the message that asked, even with the whole conversation granted;
// every path it takes checks each message (Reads, Within, Bounds), so
// CanRead is false for it.
func (a Access) CanRead() bool {
	return a.readsAll()
}

// SearchesFor reports whether the caller may search the workspace for
// the people of this conversation (search.SearchWorkspace with Within): as
// one who reads it whole, or by an invocation whose grant is the
// conversation, as an assistant asked in a direct conversation of people.
// What it finds of the conversation itself it still reads only by Reads,
// so never past the message that asked.
func (a Access) SearchesFor() bool {
	return a.readsAll() || slices.ContainsFunc(a.Invocations, func(i Invocation) bool { return i.Grant.Reach == ReachConversation })
}

// readsAll is whether the caller reads every message of the channel: as
// a member, or as a public channel's reader.
func (a Access) readsAll() bool {
	return a.Joined() || a.Channel.Kind == KindPublic && a.Caller.ReadsPublic()
}

// Reads reports whether the caller reads m: everything a member or a
// public channel's reader reads, an agent that is no member only what one
// of its invocations' grants reads (Invocation.Reads).
func (a Access) Reads(m Message) bool {
	return a.readsAll() || slices.ContainsFunc(a.Invocations, func(i Invocation) bool { return i.Reads(m) })
}

// ReadsDocument reports whether the caller reads the document whose message
// m is: who reads the conversation, and an agent that is no member only by
// an invocation whose grant reads the message and takes in documents
// (ADR 0040).
func (a Access) ReadsDocument(m Message) bool {
	return a.readsAll() || slices.ContainsFunc(a.Invocations, func(i Invocation) bool { return i.Grant.Documents && i.Reads(m) })
}

// Writes reports whether the caller may write the reply: a member may
// write any of its own, an agent that is no member only an open
// invocation's reply.
func (a Access) Writes(replyID uuid.UUID) bool {
	return a.Joined() || slices.ContainsFunc(a.Invocations, func(i Invocation) bool { return i.ReplyID == replyID })
}

// Bounds is what the caller reads for a store's query to filter by: nil
// for one who reads the whole channel, else its invocations' grants.
func (a Access) Bounds() *ReadBounds {
	if a.readsAll() {
		return nil
	}
	b := bounds(a.Invocations)
	return &b
}

// Within keeps of messages those the caller reads (Reads).
func (a Access) Within(messages []Message) []Message {
	if a.readsAll() {
		return messages
	}
	return slices.DeleteFunc(slices.Clone(messages), func(m Message) bool { return !a.Reads(m) })
}

// bounds are what the invocations read, by the rules of Invocation.Reads.
func bounds(invocations []Invocation) ReadBounds {
	var b ReadBounds
	for _, i := range invocations {
		b.Messages = append(b.Messages, i.ReplyID)
		upTo := cmp.Or(i.MessageID, i.ReplyID)
		switch i.Grant.Reach {
		case ReachMessage:
			b.Messages = append(b.Messages, i.MessageID)
		case ReachThread:
			if root := cmp.Or(i.ThreadRootID, i.MessageID); root != (uuid.UUID{}) {
				b.Threads = append(b.Threads, ThreadBound{Root: root, UpTo: upTo})
			}
		case ReachConversation:
			if upTo.Compare(b.UpTo) > 0 {
				b.UpTo = upTo
			}
		}
	}
	return b
}

// Invoke is one agent a message (or a wake) asks: as a member, or
// without membership, which only the invocations module admits.
type Invoke struct {
	AgentID   uuid.UUID
	AgentKind identity.Kind
	// Member: the agent is a member of the conversation and is reached as
	// today; the call is logged.
	Member  bool
	Channel Channel
	// Message is the message that asked; zero for a wake without one.
	Message Message
	ReplyID uuid.UUID
	// AskerID is who asked, zero for a wake no person is behind;
	// AskerGuest and AskerMember what they are here; AskerReads what they
	// read of the conversation from the message (the zero Grant: nothing
	// but ids), which caps the grant.
	AskerID                 uuid.UUID
	AskerGuest, AskerMember bool
	AskerReads              Grant
	Asked                   Asking
	// CallID is the id of a workflow step's call (AgentAsk); zero makes one.
	CallID uuid.UUID
	// Until is when a workflow's step stops waiting for an agent that runs
	// outside (AgentAsk); zero for any other call.
	Until time.Time
	// Members are the conversation's members as the transaction reads
	// them, for an agent that is no member (MembersFor): who must say yes,
	// whether a guest or the agent's owner is among them. Nil for a member.
	Members []uuid.UUID
}

// Invoked is the port's answer to Invoke: admitted, with the Invocation
// chat checks the agent's reads and writes by (Grant zero for a member);
// refused with the Problem the reply closes with at once; or not asked at
// all (NotAsked), as today for an agent that is no member.
type Invoked struct {
	Invocation Invocation
	Problem    AnswerProblem
	NotAsked   bool
}

// Admitted reports whether the agent answers.
func (i Invoked) Admitted() bool { return i.Problem == "" && !i.NotAsked }

// Invocations is the log and the grants of agents' calls (the invocations
// module, ADR 0040). Chat calls Invoke in the transaction that stores the
// message or opens the answer (ctx carries it), Closed in the one that
// closes the answer, Open where an agent that is no member reads or
// writes, and Depth for a message an agent posts.
type Invocations interface {
	// Invoke decides and logs one agent a message or a wake asks.
	Invoke(ctx context.Context, in Invoke) (Invoked, error)
	// Open lists the agent's open invocations in the channel.
	Open(ctx context.Context, agentID, channelID uuid.UUID) ([]Invocation, error)
	// Closed closes the invocation whose reply is replyID with how its
	// answer closed; nothing for a reply of none.
	Closed(ctx context.Context, replyID uuid.UUID, a Answer) error
	// AnsweredAs closes the open call of the agent in the channel whose
	// reply is replyID as answered by its message instead, in ctx's
	// transaction, for an agent that is a member (by now), and returns the
	// message; of a call answered before, the one that did. ErrNoCall when
	// there is none.
	AnsweredAs(ctx context.Context, agentID, channelID, replyID, message uuid.UUID) (uuid.UUID, error)
	// Depth is the depth of a message author, of kind, posts in the
	// channel: 0 for a person's.
	Depth(ctx context.Context, author uuid.UUID, kind identity.Kind, channelID uuid.UUID) (int, error)
}

// NoInvocations, the default, is chat without the invocations module, which fails
// closed: a member answers, unlogged, and every agent that is no member
// is not asked, so no agent reads a conversation it is not in (docs/explanation/agents.md,
// "Ownership"); a hosted assistant mentioned in a direct conversation of
// people does not answer either.
type NoInvocations struct{}

// Invoke implements Invocations: a member answers, unlogged; no other.
func (NoInvocations) Invoke(_ context.Context, in Invoke) (Invoked, error) {
	return Invoked{NotAsked: !in.Member}, nil
}

// Open implements Invocations: no agent reads where it is no member.
func (NoInvocations) Open(context.Context, uuid.UUID, uuid.UUID) ([]Invocation, error) {
	return nil, nil
}

// Closed implements Invocations: nothing was logged.
func (NoInvocations) Closed(context.Context, uuid.UUID, Answer) error { return nil }

// AnsweredAs implements Invocations: nothing was called.
func (NoInvocations) AnsweredAs(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, uuid.UUID) (uuid.UUID, error) {
	return uuid.UUID{}, ErrNoCall
}

// Depth implements Invocations: a message keeps what it declared.
func (NoInvocations) Depth(context.Context, uuid.UUID, identity.Kind, uuid.UUID) (int, error) {
	return 0, nil
}

// SetInvocations lets agents answer where they are no member, as the
// invocations module decides; every role that builds chat sets it before
// it serves (internal/app).
func (s *Service) SetInvocations(i Invocations) { s.invocations = i }

// Invoke asks the port about one agent (Invocations.Invoke).
func (k Kernel) Invoke(ctx context.Context, in Invoke) (Invoked, error) {
	return k.s.invocations.Invoke(ctx, in)
}

// AnswerClosed closes the invocation of the reply (Invocations.Closed),
// in the transaction that closes its answer.
func (k Kernel) AnswerClosed(ctx context.Context, replyID uuid.UUID, a Answer) error {
	return k.s.invocations.Closed(ctx, replyID, a)
}

// AnsweredAs closes a member's call as answered by its message
// (Invocations.AnsweredAs).
func (k Kernel) AnsweredAs(ctx context.Context, agentID, channelID, replyID, message uuid.UUID) (uuid.UUID, error) {
	return k.s.invocations.AnsweredAs(ctx, agentID, channelID, replyID, message)
}

// AgentDepth is the depth of m, posted by an author of kind: what it
// declares, and for an agent at least what its open invocations there
// give (docs/explanation/agents.md, "Hops and loops").
func (k Kernel) AgentDepth(ctx context.Context, kind identity.Kind, m Message) (int, error) {
	if kind == identity.KindPerson {
		return m.AgentDepth, nil
	}
	d, err := k.s.invocations.Depth(ctx, m.AuthorID, kind, m.ChannelID)
	return max(d, m.AgentDepth), err
}

// AskerReadsOf is what p reads of the conversation channelID for an
// invocation's grant (Invoke.AskerReads): as a member (member), the
// conversation where p may read chat there (a key's chat:read scope and
// channel limit) and its documents only with channel-documents:read too, else
// ids; nothing but ids (the zero Grant) for anyone else. A browser
// session may do both.
func AskerReadsOf(p identity.Principal, member bool, channelID uuid.UUID) Grant {
	if !member {
		return Grant{}
	}
	if !p.Allows(identity.ScopeChatRead) || !p.Reaches(channelID) {
		return Grant{Reach: ReachIDs}
	}
	return Grant{Reach: ReachConversation, Documents: p.Allows(identity.ScopeChannelDocumentsRead)}
}

// MembersFor is the conversation's members as tx reads them, for an
// agent that is no member there (Invoke.Members); none for a member,
// which reads as one. They are read in the message's transaction, so the
// port decides on the members the message was posted among.
func MembersFor(ctx context.Context, tx Store, channelID uuid.UUID, member bool) ([]uuid.UUID, error) {
	if member {
		return nil, nil
	}
	members, err := tx.MembersOfChannel(ctx, channelID)
	if err != nil {
		return nil, fmt.Errorf("read the members: %w", err)
	}
	ids := make([]uuid.UUID, len(members))
	for i, m := range members {
		ids[i] = m.UserID
	}
	return ids, nil
}

// StillInvoked checks again, in a write's transaction, that the caller of
// a still has the open invocation whose reply is replyID: it may have
// closed, or its read handle ended, since a was read.
func (k Kernel) StillInvoked(ctx context.Context, a Access, replyID uuid.UUID) error {
	open, err := k.s.invocations.Open(ctx, a.Caller.UserID, a.Channel.ID)
	if err != nil {
		return fmt.Errorf("read invocations: %w", err)
	}
	if !slices.ContainsFunc(open, func(i Invocation) bool { return i.ReplyID == replyID }) {
		return ErrForbidden
	}
	return nil
}
