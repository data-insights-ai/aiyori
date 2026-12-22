// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notify

import (
	"context"
	"time"
	"uuid"
)

// Store is what notify's root and every part read: transactions,
// events, settings, overrides and one notification. Each part's Store adds
// its own (internal/notify/<part>/store.go); internal/notify/postgres
// implements them all.
type Store interface {
	// InTx runs fn with a Store whose writes commit together or not at all.
	InTx(ctx context.Context, fn func(context.Context, Store) error) error
	// Emit writes a realtime event; only inside InTx, so it commits with
	// the change it reports.
	Emit(ctx context.Context, e Event) error

	// SettingsOf returns the stored settings of those of ids that have any.
	SettingsOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Settings, error)
	// KeywordSettings returns the settings of everyone who has keywords,
	// by person.
	KeywordSettings(ctx context.Context) ([]Settings, error)
	// KeywordHolders is how many people have keywords, counted no further
	// than most.
	KeywordHolders(ctx context.Context, most int) (int, error)
	// PushAllCandidates lists, by person, everyone whose push level for
	// the conversation may be all (Settings.PushLevelIn), members or not:
	// their own push level, else their level, is all, or their override
	// for the conversation's push level, else its level, is all. It is
	// more than PushingAll keeps, never less.
	PushAllCandidates(ctx context.Context, channelID uuid.UUID) ([]uuid.UUID, error)
	// PushAllCandidateCount is how many PushAllCandidates lists, counted
	// no further than most.
	PushAllCandidateCount(ctx context.Context, channelID uuid.UUID, most int) (int, error)
	// ChannelSettingsOfUser lists a person's overrides, by channel id.
	ChannelSettingsOfUser(ctx context.Context, userID uuid.UUID) ([]ChannelSettings, error)
	// ChannelSettingsOf returns the overrides for one conversation of those
	// of ids that have one.
	ChannelSettingsOf(ctx context.Context, channelID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]ChannelSettings, error)

	// Notification returns one notification; ErrNotFound when none has
	// the id.
	Notification(ctx context.Context, id uuid.UUID) (Notification, error)
}

// Conversations is what notify asks the chat module (wired in
// internal/app). Errors for a conversation that does not exist or that
// the person may not read wrap ErrNotFound.
type Conversations interface {
	// Members lists the people in a conversation, for keyword matches in
	// a small one and for the push of every message in a small one.
	Members(ctx context.Context, channelID uuid.UUID) ([]uuid.UUID, error)
	// MemberCount is how many people are in a conversation, counted no
	// further than most; none for one that is gone.
	MemberCount(ctx context.Context, channelID uuid.UUID, most int) (int, error)
	// Text is a message's current text through chat's body reader; false
	// when the server has none (deleted, end-to-end encrypted).
	Text(ctx context.Context, channelID, messageID uuid.UUID) (string, bool, error)
	// Unread lists the caller's conversations that have unread messages.
	Unread(ctx context.Context) ([]Conversation, error)
	// UnreadThreads lists the threads the caller follows that have replies
	// from others they have not read, newest reply first, at most max.
	UnreadThreads(ctx context.Context, max int) ([]Thread, error)
	// Readable returns nil when the person may read the conversation.
	Readable(ctx context.Context, userID, channelID uuid.UUID) error
	// Reachable returns those of ids who may be told about a conversation
	// now: enabled accounts that are its members. For a zero channel id,
	// the enabled accounts among ids.
	Reachable(ctx context.Context, channelID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error)
	// ReadStates reports whether each of ids read a message, in the thread
	// of threadRootID when it is not zero, else in the conversation; one
	// without a read position there is left out. Chat's rule: the position
	// is at or past it and, for an assistant's answer, they marked it read
	// after it closed.
	ReadStates(ctx context.Context, channelID, threadRootID, messageID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]bool, error)
	// Reactions returns the reactions to each of the messages that the
	// viewer may know of who gave them, oldest first, by message id: a
	// guest only those of the members of the message's conversation
	// (docs/explanation/guests.md). A message that is gone or deleted has none. It checks
	// no caller.
	Reactions(ctx context.Context, viewerID uuid.UUID, messages []MessageIn) (map[uuid.UUID][]Reaction, error)
}

// MessageIn names a message and the conversation it is in.
type MessageIn struct {
	ChannelID, MessageID uuid.UUID
}

// Conversation is one of the caller's conversations with unread messages.
type Conversation struct {
	ChannelID     uuid.UUID
	Direct        bool
	Unread        int
	LastMessageAt time.Time
}

// Filter narrows MarkAllRead to one conversation or thread, but for its
// reactions, which are marked by their ids; zero ids match every one,
// reactions too.
type Filter struct {
	ChannelID    uuid.UUID
	ThreadRootID uuid.UUID
}

// Thread is a thread the caller follows with replies they have not read.
type Thread struct {
	ChannelID   uuid.UUID
	RootID      uuid.UUID
	Unread      int
	LastReplyAt time.Time
}
