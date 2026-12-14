// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// EventType names what changed, in the past tense.
type EventType string

// The events. Their names and identifiers are what the web app's realtime
// client maps to the queries it refetches (web/src/realtime/).
const (
	MessagePosted   EventType = "message.posted"
	MessageEdited   EventType = "message.edited"
	MessageDeleted  EventType = "message.deleted"
	ChannelUpdated  EventType = "channel.updated"
	MemberAdded     EventType = "member.added"
	MemberRemoved   EventType = "member.removed"
	ChannelsChanged EventType = "channels.changed"
	ChannelRead     EventType = "channel.read"
	MentionAdded    EventType = "mention.added"
	ReactionAdded   EventType = "reaction.added"
	ReactionRemoved EventType = "reaction.removed"
	ThreadRead      EventType = "thread.read"
	// ThreadFollowed and ThreadUnfollowed: a person followed or unfollowed
	// a thread by choice; their other devices refetch it.
	ThreadFollowed   EventType = "thread.followed"
	ThreadUnfollowed EventType = "thread.unfollowed"
	// ChannelMadePrivate: a public channel became private. The api drops
	// every subscription to it, so those who are no members stop hearing
	// of it; members subscribe again.
	ChannelMadePrivate EventType = "channel.private"
	MessagePinned      EventType = "message.pinned"
	MessageUnpinned    EventType = "message.unpinned"
	MessageSaved       EventType = "message.saved"
	MessageUnsaved     EventType = "message.unsaved"
	// StatusChanged: a person set or cleared their status; to the modules
	// alone, and the relay queues their state (presence.Service.Changed).
	StatusChanged EventType = "status.changed"
	// SidebarChanged: a person changed their sidebar; their other devices
	// refetch it.
	SidebarChanged EventType = "sidebar.changed"
	// StatisticsChanged: a message was posted, deleted, imported or expired,
	// or a file deleted, so the workspace's statistics changed; for the
	// admins, who read them (identity.AdminsTopic).
	StatisticsChanged EventType = "statistics.changed"
	// GroupLinksChanged: a group was linked to the channel or unlinked, or a
	// member came or stopped coming through one (Member.groups); its
	// members refetch the links and the members.
	GroupLinksChanged EventType = "group_links.changed"
	// TypingStarted goes out at once through presence's Publisher, not the
	// outbox: it is worth nothing later.
	TypingStarted EventType = "typing.started"
	// ChannelAdvanced: what a list of conversations shows of one changed
	// (a message that can be unread, a mention of the whole channel, its
	// name, settings or members, a deleted message). The relay sends it to
	// each member's own topic with the conversation's positions (seq,
	// lastMsgSeq, lastBroadcastSeq, lastMetaSeq), as members follow only
	// the conversation on their screen (ADR 0032); it is not written to
	// the outbox.
	ChannelAdvanced EventType = "channel.advanced"
	// ThreadAdvanced: a thread got a reply or an answer in it closed. The
	// relay sends it to the own topic of each member who follows the
	// thread; it is not written to the outbox.
	ThreadAdvanced EventType = "thread.advanced"
	// AnswerUpdated: an assistant's answer changed its text or state; it
	// comes often while the answer streams, so the client refetches only
	// the message and its thread.
	AnswerUpdated EventType = "answer.updated"
	// MessagesExpired: retention removed old threads of the channel; the
	// client refetches what it shows of it.
	MessagesExpired EventType = "messages.expired"
	// MessagesImported: an import added history to the channel; the client
	// refetches what it shows of it.
	MessagesImported EventType = "messages.imported"
	// InteractionAnswered: someone answered a message's buttons or form
	// (userId names them); integrations send the answer to its sender.
	InteractionAnswered EventType = "interaction.answered"
	// InteractionUpdated: the sender changed or closed the interaction.
	InteractionUpdated EventType = "interaction.updated"
	// MessageAcknowledged and MessageUnacknowledged: someone (userId)
	// acknowledged a message that asks for it, or took that back.
	MessageAcknowledged   EventType = "message.acknowledged"
	MessageUnacknowledged EventType = "message.unacknowledged"
	// AttachmentScanned: the malware scanner is done with a file (attachmentId);
	// its uploader alone hears it while no message holds the file.
	AttachmentScanned EventType = "attachment.scanned"
)

// PublicChannels is the realtime channel everyone signed in may follow:
// a public channel was created, renamed or archived, someone changed
// their status, or the custom emoji changed.
const PublicChannels = "public-channels"

// ChannelTopic is the realtime channel of a conversation's members and
// readers; UserTopic is one person's.
func ChannelTopic(id uuid.UUID) string { return "channel:" + id.String() }

// UserTopic is the realtime channel of one account.
func UserTopic(id uuid.UUID) string { return "user:" + id.String() }

// Event is a change that other browsers should see. It carries identifiers
// only, never text: a client refetches through the API, which checks what
// it may see (docs/explanation/architecture.md, Realtime). Zero ids are
// left out of the message.
type Event struct {
	Type      EventType
	Topic     string
	ChannelID uuid.UUID
	MessageID uuid.UUID
	UserID    uuid.UUID
	// ThreadRootID names the thread of a reply, so a client refetches it.
	ThreadRootID uuid.UUID
	AttachmentID uuid.UUID // a file whose state changed (AttachmentScanned)
	// Seq is the conversation's position the change took (ADR 0032); the
	// store sets it when it writes a Positioned event, zero for the others.
	Seq int64
	// News says the change can be unread to someone: a message shown in
	// the channel, an answer that closed, an import. Broadcast says it
	// mentions the whole channel. Meta says it changes the conversation's
	// entry in a list: its name, settings or members. Each moves its part
	// of the conversation's head, and only these changes are told to who
	// does not look at the conversation; none is sent.
	News      bool
	Broadcast bool
	Meta      bool
	// ThreadNews says the change can be unread in its thread (ThreadRootID):
	// a reply, an answer there that closed. Those who follow the thread
	// and do not look at the conversation are told (ThreadAdvanced); it is
	// not sent.
	ThreadNews bool
}

// Advance is how a conversation's head stands after a change that moved
// what a list of conversations shows of it: the positions a
// ChannelAdvanced carries.
type Advance struct {
	Seq              int64
	LastMsgSeq       int64
	LastBroadcastSeq int64
	LastMetaSeq      int64
	// Large says the conversation is large (LargeFrom): its members hear
	// of it on its head topic. LargeSince is when it last became so; zero
	// for one that never was. Neither is sent to a browser.
	Large      bool
	LargeSince time.Time
}

// A conversation is large from LargeFrom members and small again below
// SmallBelow (ADR 0032): the server decides it, there is no setting. The
// gap keeps one that hovers around a number from switching with every
// member. Below LargeFrom a change of a list entry costs a read of the
// members' ids and a publish to each, at most 99; from it one publish,
// and the members hear how the conversation stands up to two seconds
// later, while mentions, alerts and read positions still come at once.
const (
	LargeFrom  = 100
	SmallBelow = 80
)

// HeadTopic is the realtime channel on which a conversation's members
// hear how it stands, whether they look at it or not: the server
// subscribes the connections of a large conversation's members to it,
// and a key limited to channels to that of each of its channels.
func HeadTopic(id uuid.UUID) string { return "head:" + id.String() }

// ListChanged reports whether the change moves what a list of
// conversations shows of its conversation, so members who do not look at
// it are told.
func (e Event) ListChanged() bool { return e.News || e.Broadcast || e.Meta }

// Positioned reports whether the event is a change of its conversation
// told on the conversation's own topic: it takes the conversation's next
// position and is kept in its changes (ChangesSince). A copy on a
// person's topic and the ephemeral ones are not.
func (e Event) Positioned() bool {
	return e.ChannelID != (uuid.UUID{}) && e.Topic == ChannelTopic(e.ChannelID)
}

// Events collects the events of one transaction, so a change and its
// events commit together.
type Events struct {
	tx     Store
	events []Event
	// counted: a change the statistics count, told to the admins once.
	counted bool
	// broadcast are the conversations a change of this transaction
	// mentions as a whole (Broadcast).
	broadcast map[uuid.UUID]bool
}

// Broadcast marks that a change of this transaction mentions the whole
// conversation, so its head moves for it (Event.Broadcast).
func (e *Events) Broadcast(channelID uuid.UUID) {
	if e.broadcast == nil {
		e.broadcast = map[uuid.UUID]bool{}
	}
	e.broadcast[channelID] = true
}

// Add writes ev with the transaction's change; a message posted, deleted,
// imported or expired counts for the statistics.
func (e *Events) Add(ev Event) {
	switch ev.Type {
	case MessagesImported:
		ev.News = true
	// What a member counts as unread may change with what expired.
	case ChannelUpdated, ChannelMadePrivate, MemberAdded, MemberRemoved, MessagesExpired:
		ev.Meta = true
	}
	e.events = append(e.events, ev)
	switch ev.Type {
	case MessagePosted, MessageDeleted, MessagesImported, MessagesExpired:
		e.counted = true
	}
}

// Counted marks a change the statistics count that has no event of its
// own, such as a file deleted before it was sent.
func (e *Events) Counted() { e.counted = true }

// ToMembers tells each member that their list of conversations changed.
func (e *Events) ToMembers(members []Member) {
	for _, m := range members {
		e.Add(Event{Type: ChannelsChanged, Topic: UserTopic(m.UserID), ChannelID: m.ChannelID})
	}
}

func (e *Events) flush(ctx context.Context) error {
	// One hint, which the relay hands to each admin after the commit, so a
	// write does not list the admins: that is identity's, once per hint.
	if e.counted {
		e.events = append(e.events, Event{Type: StatisticsChanged, Topic: identity.AdminsTopic})
	}
	for _, ev := range e.inLockOrder() {
		if ev.Positioned() && ev.MessageID != (uuid.UUID{}) && e.broadcast[ev.ChannelID] {
			ev.Broadcast = true
			delete(e.broadcast, ev.ChannelID)
		}
		if err := e.tx.Emit(ctx, ev); err != nil {
			return err
		}
	}
	return nil
}

// inTx runs fn in a transaction and writes the events it adds in the same
// transaction.
func (s *Service) inTx(ctx context.Context, fn func(ctx context.Context, tx Store, events *Events) error) error {
	return s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		events := &Events{tx: tx}
		if err := fn(ctx, tx, events); err != nil {
			return err
		}
		return events.flush(ctx)
	})
}

// ChannelEvent is an event on a conversation's own realtime channel.
func ChannelEvent(t EventType, channelID uuid.UUID) Event {
	return Event{Type: t, Topic: ChannelTopic(channelID), ChannelID: channelID}
}

// Payload is the event as the browser receives it:
// {"type":"message.posted","channelId":"…","messageId":"…","seq":7}.
func (e Event) Payload() ([]byte, error) {
	out := map[string]any{"type": string(e.Type)}
	if e.Seq != 0 {
		out["seq"] = e.Seq
	}
	for key, id := range map[string]uuid.UUID{
		"channelId": e.ChannelID, "messageId": e.MessageID, "userId": e.UserID, "threadRootId": e.ThreadRootID, "attachmentId": e.AttachmentID,
	} {
		if id != (uuid.UUID{}) {
			out[key] = id.String()
		}
	}
	return json.Marshal(out, json.Deterministic(true))
}

// Emitted are the outbox events chat writes, each by the kind of topic of
// its one canonical copy (a topic's name up to its colon); copies on other
// topics, such as a new member's own, are not it. ChannelsChanged goes to
// every member it concerns with no canonical copy, so no module hears it
// (module.CoreEvents). Presence states and typing go out without the outbox.
var Emitted = map[EventType]string{
	MessagePosted: "channel", MessageEdited: "channel", MessageDeleted: "channel", ChannelUpdated: "channel",
	MemberAdded: "channel", MemberRemoved: "channel", ChannelsChanged: "", ChannelRead: "user",
	MentionAdded: "user", ReactionAdded: "channel", ReactionRemoved: "channel",
	ThreadRead: "user", ThreadFollowed: "user", ThreadUnfollowed: "user",
	ChannelMadePrivate: "channel", MessagePinned: "channel", MessageUnpinned: "channel",
	MessageSaved: "user", MessageUnsaved: "user", StatusChanged: identity.ServerTopic, SidebarChanged: "user",
	StatisticsChanged: identity.AdminsTopic, GroupLinksChanged: "channel",
	AnswerUpdated: "channel", MessagesExpired: "channel", MessagesImported: "channel",
	InteractionAnswered: "channel", InteractionUpdated: "channel", MessageAcknowledged: "channel", MessageUnacknowledged: "channel",
	AttachmentScanned: "channel",
}

// inLockOrder is the events as they are written: those that take a
// position (Positioned) change places among themselves so that the
// conversations come in the order of their ids, the others stay where
// they are. A head's row is locked from its position to the commit, so
// two transactions that change the same two conversations must take them
// in one order, or each waits for the other. The order within a
// conversation stays.
func (e *Events) inLockOrder() []Event {
	var positioned []Event
	for _, ev := range e.events {
		if ev.Positioned() {
			positioned = append(positioned, ev)
		}
	}
	slices.SortStableFunc(positioned, func(a, b Event) int { return bytes.Compare(a.ChannelID[:], b.ChannelID[:]) })
	out := slices.Clone(e.events)
	next := 0
	for i, ev := range out {
		if ev.Positioned() {
			out[i] = positioned[next]
			next++
		}
	}
	return out
}

// MaxChanges is how many changes ChangesSince returns at most; a caller
// that gets as many asks again from the last one.
const MaxChanges = 500

// Change is one change of a conversation at its position (ADR 0032): its
// kind, as the realtime event of the same change names it, and the
// message and thread it concerns, zero for none. Identifiers only; what
// changed is read through the API.
type Change struct {
	Seq          int64
	Kind         EventType
	MessageID    uuid.UUID
	ThreadRootID uuid.UUID
}

// Changes is what changed in a conversation after a position.
type Changes struct {
	// Items are the changes, oldest first, at most MaxChanges.
	Items []Change
	// Seq is the conversation's position now; a caller that has read
	// Items to it is up to date.
	Seq int64
	// Reset says the changes after the position asked for are no longer
	// all kept (or it lies past Seq): Items is empty and the caller loads
	// the conversation anew, from Seq.
	Reset bool
}

// Personal reports whose own topic the event is told on, when it is one
// kept for sync (ADR 0032): what chat tells one person.
func (e Event) Personal() (uuid.UUID, bool) {
	rest, ok := strings.CutPrefix(e.Topic, "user:")
	if !ok {
		return uuid.UUID{}, false
	}
	id, err := uuid.Parse(rest)
	return id, err == nil
}

// ChangesAfter is what a holder of the position since is told of a
// conversation at head, given the kept changes after since, oldest first:
// them, when they are the very next ones without a gap; nothing, at the
// head; and a reset when one of them is no longer kept (it was pruned, or
// was before changes were kept) or since is past the head, a position the
// conversation never had. Every change is checked, not the first alone: a
// prune deletes in batches of no order, so a hole may lie between two
// kept changes.
func ChangesAfter(since, head int64, items []Change) Changes {
	if since == head {
		return Changes{Seq: head}
	}
	if since > head || len(items) == 0 {
		return Changes{Seq: head, Reset: true}
	}
	for i, item := range items {
		if item.Seq != since+1+int64(i) {
			return Changes{Seq: head, Reset: true}
		}
	}
	return Changes{Seq: head, Items: items}
}

// StatusEvent is StatusChanged of a person.
func StatusEvent(userID uuid.UUID) Event {
	return Event{Type: StatusChanged, Topic: identity.ServerTopic, UserID: userID}
}
