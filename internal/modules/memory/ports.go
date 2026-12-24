// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memory

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Store keeps the channels' entries and the people's notes;
// internal/postgres implements it.
type Store interface {
	// InTx runs fn with a Store whose writes commit together or not at all.
	InTx(ctx context.Context, fn func(context.Context, Store) error) error
	// Emit writes a realtime event; only inside InTx.
	Emit(ctx context.Context, e Event) error
	// Notify asks notify for notifications (an action item's owner); only
	// inside InTx, so they go out exactly when the change commits.
	Notify(ctx context.Context, m notify.Message) error

	InsertEntry(ctx context.Context, e Entry) error
	Entry(ctx context.Context, id uuid.UUID) (Entry, error)
	// EntryForUpdate reads and locks one until the transaction ends.
	EntryForUpdate(ctx context.Context, id uuid.UUID) (Entry, error)
	// UpdateEntry stores everything but the channel, kind, link, proposer
	// and creation.
	UpdateEntry(ctx context.Context, e Entry) error
	DeleteEntry(ctx context.Context, id uuid.UUID) error
	// InsertRejection keeps a rejected workflow proposal; a second one of
	// an id changes nothing. Rejection reads one, ErrNotFound for none;
	// ForgetRejections removes those from before.
	InsertRejection(ctx context.Context, r Rejection) error
	Rejection(ctx context.Context, entryID uuid.UUID) (Rejection, error)
	ForgetRejections(ctx context.Context, before time.Time) error
	// EntriesOf lists a channel's entries after the cursor id, by id,
	// those of f only.
	EntriesOf(ctx context.Context, channelID uuid.UUID, f Filter, after uuid.UUID, limit int) ([]Entry, error)
	// ProposalsIn lists up to limit proposals that wait for a person (not in
	// effect) in the channels, by creation then id, behind the entry created
	// at afterAt with afterID.
	ProposalsIn(ctx context.Context, channels []uuid.UUID, afterAt time.Time, afterID uuid.UUID, limit int) ([]Entry, error)
	// CountEntries counts a channel's entries and its proposals among them.
	CountEntries(ctx context.Context, channelID uuid.UUID) (all, proposed int, err error)
	// Remembered lists up to limit of a channel's confirmed entries that
	// are not closed, newest first.
	Remembered(ctx context.Context, channelID uuid.UUID, limit int) ([]Entry, error)
	// FindEntries lists up to q.Limit entries in effect, closed ones too, by
	// the words of their text, the newest change first.
	FindEntries(ctx context.Context, q search.TextQuery) ([]Entry, error)
	// FollowUpsDue lists up to limit of a channel's confirmed, open entries
	// of kind that name a person (OwnerID), whose time (a question's
	// confirmation, an action item's due date) is in [from, to), by id
	// after the cursor.
	FollowUpsDue(ctx context.Context, channelID uuid.UUID, kind Kind, from, to time.Time, after uuid.UUID, limit int) ([]Entry, error)

	InsertNote(ctx context.Context, n Note) error
	// Note reads one of the person's notes; ErrNotFound for anyone else's.
	Note(ctx context.Context, userID, id uuid.UUID) (Note, error)
	UpdateNote(ctx context.Context, n Note) error
	DeleteNote(ctx context.Context, userID, id uuid.UUID) error
	// NotesOf lists the person's notes for an assistant, oldest first.
	NotesOf(ctx context.Context, userID, assistantID uuid.UUID) ([]Note, error)

	// PersonalData reads everything of one person. ErasePerson, in a
	// transaction, deletes their notes and makes those of the entries in
	// unheld name them no more, and returns how many entries still name
	// them. ForgetErased does the same for the names of erased accounts,
	// notes aside. NamingEntries are the entries that name any of people,
	// locked until the transaction ends.
	PersonalData(ctx context.Context, userID uuid.UUID) (PersonalData, error)
	ErasePerson(ctx context.Context, userID uuid.UUID, unheld []uuid.UUID) (int, error)
	ForgetErased(ctx context.Context, people, unheld []uuid.UUID) error
	NamingEntries(ctx context.Context, people []uuid.UUID) ([]Entry, error)
	// NamedPeople lists up to limit of the accounts entries still name, by
	// id after the cursor, for a demo instance's sweep.
	NamedPeople(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error)
	// ForgetMessage deletes the proposals linked to a deleted message and
	// unlinks the confirmed entries, as of at.
	ForgetMessage(ctx context.Context, messageID uuid.UUID, at time.Time) (dropped, unlinked []Entry, err error)
	// EntriesOfMessage lists the entries of a message, locked until the
	// transaction ends.
	EntriesOfMessage(ctx context.Context, messageID uuid.UUID) ([]Entry, error)
	// DeleteVisitorEntries deletes and returns the entries proposed by or
	// for the visitor, those of messages and those in channels.
	DeleteVisitorEntries(ctx context.Context, visitorID uuid.UUID, messages, channels []uuid.UUID) ([]Entry, error)
	// ExpiringEntries lists up to limit entries whose message was written
	// before the expiry's time, in its channel or in every one, by id
	// after the cursor, locked until the transaction ends; DeleteEntries
	// deletes entries. LockHolds takes chat.HoldsLock shared until the
	// transaction ends, before anything is read or asked of the holds.
	ExpiringEntries(ctx context.Context, e Expiry, after uuid.UUID, limit int) ([]Entry, error)
	DeleteEntries(ctx context.Context, ids []uuid.UUID) error
	LockHolds(ctx context.Context) error

	// InsertKept keeps an entry's former state for a legal hold.
	// KeptEntries lists up to limit of them by id after the cursor, those
	// of f only; DeleteKept removes some. HeldChannels lists the channels
	// with an entry or a kept one of a message written in [from, to), zero
	// for no bound, that is in one of channels or that one of people
	// proposed, asked for or confirmed.
	InsertKept(ctx context.Context, k KeptEntry) error
	KeptEntries(ctx context.Context, f KeptFilter, after uuid.UUID, limit int) ([]KeptEntry, error)
	DeleteKept(ctx context.Context, ids []uuid.UUID) error
	HeldChannels(ctx context.Context, channels, people []uuid.UUID, from, to time.Time) ([]uuid.UUID, error)
}

// Chat is what the module needs of conversations; *chat.Service is one.
// Each method acts for the caller in the context.
type Chat interface {
	Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error)
	Message(ctx context.Context, id uuid.UUID) (chat.MessageView, error)
	// MyChannels pages through the conversations the caller is in, within
	// a limited key's channels.
	MyChannels(ctx context.Context, after uuid.UUID, limit int, readableBy *uuid.UUID) (chat.Page[chat.ChannelView], error)
	// CanPost checks a post there: who may post keeps the channel's record.
	CanPost(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) error
	// Autonomy is the channel's autonomy in effect: whether automation's
	// entries count at once (docs/explanation/documents-and-polls.md, "Autonomy").
	Autonomy(ctx context.Context, channelID uuid.UUID) (identity.Autonomy, error)
	// MessagesByID reads the messages of a run's material, at most
	// chat.MaxMessagesByID at once, to see who wrote them.
	MessagesByID(ctx context.Context, ids []uuid.UUID) ([]chat.MessageView, []uuid.UUID, error)
	// Outcome reads a closed poll, whose decision the record keeps, and
	// Bodies its question (the body reader, ADR 0006); both check no
	// caller, since the module hears poll.closed with no one asking.
	Outcome(ctx context.Context, messageID uuid.UUID) (polls.Outcome, error)
	Bodies(ctx context.Context, channelID uuid.UUID, messageIDs []uuid.UUID) (map[uuid.UUID]string, error)
}

// Accounts tells who an account is; *identity.Service is one.
type Accounts interface {
	// PrincipalOf rebuilds a person as they sign in now, to check what an
	// action item's owner may read.
	PrincipalOf(ctx context.Context, userID, keyID uuid.UUID) (identity.Principal, error)
	// AssistantAccount is an assistant's account with its owner;
	// identity.ErrNotFound for any other id.
	AssistantAccount(ctx context.Context, id uuid.UUID) (identity.User, error)
	Kinds(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error)
}

// Reminders reminds an action item's owner on its due date;
// *reminders.Service is one.
type Reminders interface {
	// RemindOf sets the reminder as the caller, for the owner.
	RemindOf(ctx context.Context, person uuid.UUID, in reminders.NewReminder) (reminders.Reminder, error)
	// DropReminder removes it once the item is settled; checks no caller.
	DropReminder(ctx context.Context, userID, id uuid.UUID) error
}
