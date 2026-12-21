// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// MaxMarkdown bounds a message's text, in characters.
const MaxMarkdown = 40000

// Message is a message's metadata; its text is a [Version].
type Message struct {
	ID        uuid.UUID
	ChannelID uuid.UUID
	AuthorID  uuid.UUID
	CreatedAt time.Time
	// Seq is the position of its conversation the message was posted at
	// (ADR 0032); zero for one posted before positions were kept.
	Seq       int64
	EditedAt  *time.Time
	DeletedAt *time.Time
	// ThreadRootID is the message whose thread this one replies in; zero
	// for a message in the channel. Threads have one level.
	ThreadRootID uuid.UUID
	// AlsoInChannel says a reply shows in the channel too.
	AlsoInChannel bool
	// NoPreviews: its links get no previews: a switch was off when it was
	// posted or edited (Service.PreviewsOff), which an edit never clears,
	// or for a relayed copy its origin said so (NewMessage.NoPreviews).
	NoPreviews bool
	// Answer is the state of an assistant's answer to a mention; zero for
	// every other message.
	Answer Answer
	// ReadGrant is what the call of an agent that is no member could read
	// to write this reply (ADR 0040), set as the reply is stored and
	// shown to every reader; zero on every other message.
	ReadGrant Grant
	// Quote names the message this one quotes (Service.Quote); zero for
	// every other message.
	Quote Quote
	// Imported says an import from another chat system brought the
	// message in (ImportMessage).
	Imported bool
	// Origin is where a message relayed from the other side of a shared
	// channel was written; zero for every other message.
	Origin Origin
	// Priority is a thread's first message's level and whether it asks to be
	// acknowledged; zero for standard and for every reply.
	Priority Priority
	// AgentDepth is how many A2A hops led to the message, as the client
	// that posted it declared (NewMessage.AgentDepth): the runs that answer
	// it start that deep in a chain of agents. Zero for a person's.
	AgentDepth int
	// System is what a system message records; nil for every other
	// message.
	System *System
	// Persona is the display name and emoji the message shows under: an
	// incoming webhook's or a channel's webhook workflow's, where it allows
	// one; nil for every other message. The author stays the integration's
	// or the workflow's own account, never a person.
	Persona *Persona
	// Automation names the person's own workflow that posted the message
	// for its author; nil for every other message.
	Automation *Automation
	// Cards are the structured blocks under the text that an incoming
	// webhook or an import gave it (CheckCards); nil for most messages.
	Cards []rich.Card
}

// Origin is a relayed message's id and author on the other side of a
// shared channel (internal/modules/shares), and that author's name there.
// The message's own author is the account the other organization posts
// as. AuthorName is empty once that side said its author was removed.
// ChangedAt is when the message last changed there: an older change
// that arrives later is not applied.
type Origin struct {
	ID         uuid.UUID
	AuthorID   uuid.UUID
	AuthorName string
	ChangedAt  time.Time
}

// Relayed reports whether the message came from the other side of a
// shared channel.
func (m Message) Relayed() bool { return m.Origin.ID != (uuid.UUID{}) }

// Quote is the message a quote holds the words of, with its author and
// time, so readers who cannot read the original still see whose they are.
// MessageID is zero once retention removed the original; author and time
// stay.
type Quote struct {
	MessageID uuid.UUID
	AuthorID  uuid.UUID
	CreatedAt time.Time
}

// Deleted reports whether the message was deleted; it has no text then.
func (m Message) Deleted() bool { return m.DeletedAt != nil }

// Reply reports whether the message is a reply in a thread.
func (m Message) Reply() bool { return m.ThreadRootID != (uuid.UUID{}) }

// Version is one text of a message: 1 as posted, higher after each edit.
type Version struct {
	MessageID uuid.UUID
	Number    int
	Markdown  string
	CreatedAt time.Time
}

// Thread sums up the replies to a message that are not deleted.
type Thread struct {
	Replies     int
	LastReplyAt time.Time
}

// MessageView is a message with its current text, its files and its
// reactions, all empty when deleted, and its thread, zero when it has no replies.
type MessageView struct {
	Message
	// AuthorKind is what the author is, which the modules decide by.
	AuthorKind identity.Kind
	// AuthorParty is what the API shows the author as (ADR 0040); empty
	// where only AuthorKind was looked up (AuthorPartyOrKind).
	AuthorParty identity.Party
	Markdown    string
	// Ciphertext is, in an end-to-end encrypted channel, the current
	// version as its author's browser encrypted it (Sealed); Markdown is
	// empty there.
	Ciphertext  string
	Thread      Thread
	Attachments []Attachment
	Reactions   []ReactionSummary
	// Saved reports whether the caller saved the message.
	Saved bool
	// Acknowledgements are who acknowledged a message that asks for it,
	// the first first; nil for one that does not or is deleted.
	Acknowledgements []Acknowledgement
	// Following reports, for a thread's first message, whether the caller
	// follows its thread; false for a reply.
	Following bool
	// Interaction is its buttons and form, nil for a message without.
	Interaction *InteractionView
	// SealedPoll is the poll of an end-to-end encrypted channel's message,
	// nil for a message that is none.
	SealedPoll *SealedPollView
	// NotAsked is set by Post only, for its author: the assistants the
	// text names that it did not ask.
	NotAsked []NotAsked
	// Previews are the link previews fetched for the text, by position.
	Previews []LinkPreview
	// Answers is set by Post only, for its author: the replies it opened,
	// one per assistant it asked, so a caller follows them by id.
	Answers []uuid.UUID
}

// MaxAgentDepth bounds a chain of agents through Aiyori: a message may
// declare at most this many A2A hops, and a run this deep hands nothing
// to another agent (assistant.MaxAgentDepth).
const MaxAgentDepth = 3

// AgentHopsKey is the A2A message metadata that says how many hops led to
// a message, under a key of Aiyori's own that no other agent's metadata
// claims by accident. Aiyori's own client sends it (the connectors
// module's A2A client) and its server reads it (the agents module), so an
// agent that passes it on lets the chain stop at MaxAgentDepth.
const AgentHopsKey = "aiyori.hops"

// NewMessage is what a message is posted with. A reply names its thread's
// first message and may be shown in the channel too. Its text may be
// empty when it attaches the caller's uploads to that channel.
type NewMessage struct {
	// ID, when set, is the new message's id and makes posting idempotent:
	// a message of the caller with this id is returned as it is. The
	// scheduler retries a send with the same id (internal/modules/schedule).
	ID            uuid.UUID
	Markdown      string
	ThreadRootID  uuid.UUID
	AlsoInChannel bool
	AttachmentIDs []uuid.UUID
	// Origin marks a message relayed from the other side of a shared
	// channel; only the integrations module sets it, never the API. Its
	// text must mention nobody (mentions.Escape).
	Origin Origin
	// NoPreviews is a relayed copy's Message.NoPreviews, as its origin
	// decided; only with Origin.
	NoPreviews bool
	// AgentDepth is how many A2A hops led to the message, 0 to
	// MaxAgentDepth; an outside agent's endpoint declares it, so the runs
	// that answer hand no more to other agents than the chain allows.
	AgentDepth int
	// Persona is the name and icon an integration's or a channel's
	// workflow's account posts under, set only after its webhook allowed
	// it (a person's own workflow never does: it posts as them).
	Persona *Persona
	// Automation marks the message as posted by the author's own workflow
	// on their behalf; only the workflows module sets it, for the person
	// whose workflow it runs, never the API.
	Automation *Automation
	// Cards are the structured blocks under the text that an incoming
	// webhook or an import gave it (CheckCards); nil for most messages.
	Cards []rich.Card
	// Interaction gives the message buttons and a form; its text may then
	// be empty.
	Interaction *NewInteraction
	// Poll makes the message a poll whose question is its text; the
	// polls part derives Interaction from it (polls.Prepare).
	Poll *NewPoll
	// Priority marks a thread's first message important or urgent and may
	// ask its readers to acknowledge it; a reply takes none.
	Priority Priority
	// Sealed is the message of an end-to-end encrypted channel, which
	// then has no Markdown, interaction or cards; nil elsewhere.
	Sealed *Sealed
	// SealedPoll makes a sealed message a poll whose question and options
	// are in its ciphertext; only with Sealed (polls.PrepareSealed).
	SealedPoll *NewSealedPoll
}

// Structured reports whether n carries more than text and files that the
// server builds or shows: a form, a poll or cards. A sealed poll
// (SealedPoll) is none: the server shows nothing of it but its modes.
func (n NewMessage) Structured() bool {
	return n.Interaction != nil || n.Poll != nil || len(n.Cards) > 0
}

// NormalizeMarkdown trims trailing space from a message's text and checks
// that it is 1 to 40000 characters; other modules that keep text to post
// later (drafts, scheduled messages) check it the same way.
func NormalizeMarkdown(raw string) (string, error) {
	text := strings.TrimRight(raw, " \t\r\n")
	if strings.TrimSpace(text) == "" || utf8.RuneCountInString(text) > MaxMarkdown || !utf8.ValidString(text) {
		return "", fmt.Errorf("%w: markdown: 1 to %d characters of text", ErrInvalidInput, MaxMarkdown)
	}
	return text, nil
}

// AnswerText is text as an assistant's answer stores it: trimmed, and
// cut to the length of a message. Who writes an answer reads its mentions
// in this text, since trimming and cutting can end a code block or span.
func AnswerText(text string) string {
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) <= MaxMarkdown {
		return text
	}
	return string([]rune(text)[:MaxMarkdown])
}

// withFileLimit gives a its limit of files per message from the rules.
func (s *Service) withFileLimit(ctx context.Context, a Access) (Access, error) {
	rules, err := s.rules(ctx)
	a.maxFiles = rules.MaxAttachments
	return a, err
}

// message loads a message and the caller's access to its channel, which
// must read every message there or this one by a conversation grant
// (accessTo, Access.Reads).
func (s *Service) message(ctx context.Context, id uuid.UUID) (Message, Access, error) {
	return s.messageBy(ctx, id, s.accessTo)
}

// readMessage is message for a caller that reads it by any grant of its
// invocations (access): only the reads of a message and of a thread, and
// the writing of a reply, take it.
func (s *Service) readMessage(ctx context.Context, id uuid.UUID) (Message, Access, error) {
	return s.messageBy(ctx, id, s.access)
}

func (s *Service) messageBy(ctx context.Context, id uuid.UUID, access func(context.Context, uuid.UUID) (Access, error)) (Message, Access, error) {
	m, err := s.store.MessageByID(ctx, id)
	if err != nil {
		return Message{}, Access{}, err
	}
	a, err := access(ctx, m.ChannelID)
	if err != nil {
		return Message{}, Access{}, err
	}
	if !a.Reads(m) {
		return Message{}, Access{}, ErrNotFound
	}
	return m, a, nil
}

// Writable refuses plain text where the server must not hold any: an
// archived channel takes no messages, and an end-to-end encrypted one gets
// its messages as MLS ciphertext (ADR 0006), never as text.
func Writable(c Channel) error {
	if c.Encrypted {
		return ErrEncrypted
	}
	if c.Archived() {
		return ErrArchived
	}
	return nil
}

// MessageEvent is an event on a message, on its channel.
func MessageEvent(t EventType, m Message) Event {
	ev := ChannelEvent(t, m.ChannelID)
	ev.MessageID = m.ID
	ev.ThreadRootID = m.ThreadRootID
	ev.News = t == MessagePosted && m.shown() && !m.Answer.Open()
	// A deleted message may have been unread to someone: their count of
	// the conversation changes, which its entry in a list shows.
	ev.Meta = t == MessageDeleted && m.shown()
	ev.ThreadNews = t == MessagePosted && m.Reply() && m.System == nil && !m.Answer.Open()
	return ev
}

// AnswerClosedEvent is AnswerUpdated for an answer that closed with it:
// an answer is posted empty and is news when it closes, so that moves
// what its conversation has unread (Event.News).
func AnswerClosedEvent(m Message) Event {
	ev := MessageEvent(AnswerUpdated, m)
	ev.News = m.shown()
	ev.ThreadNews = m.Reply()
	return ev
}

// shown reports whether the message counts as unread in its channel: one
// shown there, and no system line (docs/explanation/system-messages.md).
func (m Message) shown() bool {
	return m.System == nil && (!m.Reply() || m.AlsoInChannel)
}

// Broadcast is a mention of a whole channel: <@channel> reaches every
// member, <@here> those online.
type Broadcast string

// The broadcasts; none is the empty one.
const (
	BroadcastChannel Broadcast = "channel"
	BroadcastHere    Broadcast = "here"
)

// ErrNotifyAllRefused: the caller may not mention a whole channel
// (the workspace's NotifyAllMembers). The message is refused, not posted without the broadcast,
// so neither a person nor an API client believes the channel was told.
var ErrNotifyAllRefused = fmt.Errorf("%w: @channel and @here: only owners and admins may notify a channel this large", ErrForbidden)

// mayNotifyAll reports whether the caller may mention the whole channel:
// only those who post in it, its owners and admins always, its other
// members up to NotifyAllMembers; in an announcement channel its
// posters, however many members it has.
func (s *Service) mayNotifyAll(ctx context.Context, a Access) (bool, error) {
	if !a.Joined() {
		return false, nil
	}
	if a.Owner() || a.Admin() {
		return true, nil
	}
	if a.Channel.Posting.Announcement() {
		return s.mayPost(ctx, a)
	}
	rules, err := s.rules(ctx)
	if err != nil {
		return false, err
	}
	n, err := s.store.CountMembers(ctx, a.Channel.ID)
	if err != nil {
		return false, err
	}
	return n <= rules.NotifyAllMembers, nil
}

// Presence answers which of userIDs are online now; known is false where
// presence is not tracked. internal/chat/presence implements it.
type Presence interface {
	Online(ctx context.Context, userIDs []uuid.UUID) (online []uuid.UUID, known bool, err error)
}

// SetPresence lets <@here> reach the members online; without it <@here>
// stays a broadcast to every member.
func (s *Service) SetPresence(p Presence) { s.presence.online = p }

// noPresence knows nobody's presence.
type noPresence struct{}

func (noPresence) Online(context.Context, []uuid.UUID) ([]uuid.UUID, bool, error) {
	return nil, false, nil
}

// News is what web push asks of a new message: when it became news, its
// priority as posted and its author, whom the push names.
type News struct {
	At       time.Time
	Priority notify.Priority
	AuthorID uuid.UUID
}
