// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"context"
	"encoding/json/jsontext"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Store keeps the documents and their commits; internal/postgres
// implements it.
type Store interface {
	// InTx runs fn with a Store whose writes commit together or not at all.
	InTx(ctx context.Context, fn func(context.Context, Store) error) error
	// Emit writes an event; only inside InTx, as its last write.
	Emit(ctx context.Context, e Event) error

	// Insert stores a new document unless its conversation holds limit
	// already: then ErrConflict, also when two are created at once.
	Insert(ctx context.Context, d Document, state State, limit int) error
	// Document reads one without its text; ErrNotFound for none.
	Document(ctx context.Context, id uuid.UUID) (Document, error)
	// State reads one with its text, both of the same version.
	State(ctx context.Context, id uuid.UUID) (Document, State, error)
	// ByMessage reports whether a document has this message; OfMessages are
	// the documents of these.
	ByMessage(ctx context.Context, messageID uuid.UUID) (bool, error)
	OfMessages(ctx context.Context, messageIDs []uuid.UUID) ([]Document, error)
	// Of lists up to limit of a conversation's documents, the newest first,
	// behind the cursor before (zero for the first page).
	Of(ctx context.Context, channelID, before uuid.UUID, limit int) ([]Document, error)
	// ChannelDocument is the one a channel shows first; ErrNotFound for
	// none.
	ChannelDocument(ctx context.Context, channelID uuid.UUID) (Document, error)
	// SetChannelDocument makes a document of the channel its channel
	// document and notes at on the one before; only inside InTx.
	SetChannelDocument(ctx context.Context, channelID, id uuid.UUID, at time.Time) (Document, error)
	// SetMessage gives a document another message; only inside InTx.
	SetMessage(ctx context.Context, id, messageID uuid.UUID) (Document, error)
	// Rename stores the title, by and at.
	Rename(ctx context.Context, id uuid.UUID, title string, by uuid.UUID, at time.Time) (Document, error)
	// Lock keeps others from changing or deleting a document until the
	// transaction ends; ErrNotFound for none. Only inside InTx.
	Lock(ctx context.Context, id uuid.UUID) error
	// Delete removes a document with its commits; only inside InTx.
	Delete(ctx context.Context, id uuid.UUID) error

	// Append stores c with the state it leads to, if the document is still
	// at c.Version-1 and has no commit of c.Ref; false when another commit
	// or the same one came first. Only inside InTx.
	Append(ctx context.Context, c Commit, state State) (bool, error)
	// CommitByRef is the commit a client knows by ref; ErrNotFound for none.
	CommitByRef(ctx context.Context, id, ref uuid.UUID) (Commit, error)
	// Commits lists up to limit commits after a version, in order, without
	// a gap: none when the one right after it is gone. The first is always
	// there; the list ends with the one whose steps bring it to bytes.
	Commits(ctx context.Context, id uuid.UUID, after, limit, bytes int) ([]Commit, error)
	// FirstCommit is the version of the oldest commit kept, 0 for none.
	FirstCommit(ctx context.Context, id uuid.UUID) (int, error)

	// Unsaved lists up to limit documents with commits MarkSaved has not
	// seen: unchanged since quietSince, with at least many of them, or with
	// steps of at least bytes.
	Unsaved(ctx context.Context, quietSince time.Time, many, bytes, limit int) ([]uuid.UUID, error)
	// MarkSaved notes that a version was looked at for keeping; false when
	// that one or a later one was already. Only inside InTx.
	MarkSaved(ctx context.Context, id uuid.UUID, version int) (bool, error)
	// InsertVersion keeps the text of a version, with who sent the commits
	// after the version named after as its authors. Only inside InTx.
	InsertVersion(ctx context.Context, v Version, state State, after int) error
	// Causes are the distinct causes of the commits after a version up to
	// another, the zero Cause among them for those of people.
	Causes(ctx context.Context, id uuid.UUID, after, upTo int) ([]Cause, error)
	// Wrote is who sent the first commit after a version whose steps hold
	// text; the zero id when none does or its sender is erased.
	Wrote(ctx context.Context, id uuid.UUID, after int, text string) (uuid.UUID, error)
	// Versions lists up to limit versions, the newest first, before one
	// (zero for the first page); VersionState reads one with its text,
	// ErrNotFound for none.
	Versions(ctx context.Context, id uuid.UUID, before, limit int) ([]Version, error)
	VersionState(ctx context.Context, id uuid.UUID, version int) (Version, State, error)

	// Comments are a document's comments, the oldest first. InsertComment and
	// MoveComments store a new one and where some stand at a later version;
	// one that is there already stays. DeleteComments drops those of messages
	// that are gone. All three only inside InTx. CommentsAmong are the
	// comments these messages are.
	Comments(ctx context.Context, id uuid.UUID) ([]Comment, error)
	InsertComment(ctx context.Context, c Comment) error
	MoveComments(ctx context.Context, version int, comments []Comment) error
	DeleteComments(ctx context.Context, messageIDs []uuid.UUID) error
	CommentsAmong(ctx context.Context, messageIDs []uuid.UUID) ([]Comment, error)

	// InsertSealed makes a stored document of version 0 a sealed one, with
	// its first snapshot, sealed in epoch; AppendSealed stores the entry
	// that makes the next version, false when the document is no longer at
	// the one before; InsertObjection false when the member objected to that
	// snapshot already. All only inside InTx.
	InsertSealed(ctx context.Context, first Entry, epoch int64) error
	AppendSealed(ctx context.Context, e Entry, epoch int64) (bool, error)
	InsertObjection(ctx context.Context, e Entry) (bool, error)
	// Sealings is what is known of those of ids that are sealed.
	Sealings(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Sealing, error)
	// SealedByRef is the entry or objection a device knows by ref;
	// ErrNotFound for none.
	SealedByRef(ctx context.Context, id, ref uuid.UUID) (Entry, error)
	// SealedAfter lists entries as Commits lists commits; Objections those
	// to the snapshot of a version by their refs, behind after.
	SealedAfter(ctx context.Context, id uuid.UUID, after, limit, bytes int) ([]Entry, error)
	Objections(ctx context.Context, id uuid.UUID, version int, after uuid.UUID, limit, bytes int) ([]Entry, error)
	// Snapshots lists up to limit snapshots as versions, the newest first,
	// before one (zero for the first page), each by who sealed it.
	Snapshots(ctx context.Context, id uuid.UUID, before, limit int) ([]Version, error)
	// MarkDue marks and lists the sealed documents whose newest snapshot is
	// older than before and whose text changed since: in one conversation,
	// or in every one for the zero id. Only inside InTx.
	MarkDue(ctx context.Context, channelID uuid.UUID, before time.Time) ([]Document, error)
	// SealedBy reads what a person's devices sealed, for their export, by
	// document and ref, up to limit behind after.
	SealedBy(ctx context.Context, person uuid.UUID, after Entry, limit int) ([]Entry, error)
	EditStore

	// Unindexed lists up to limit documents, of this schema or an earlier
	// one, that changed since SetIndex wrote their index, the newest change
	// first, and never a sealed one. SetIndex writes that of d, unless it
	// changed again, is gone or sealed or has its index already. IndexFailed puts a document behind the others
	// until SetIndex writes its index. Find lists up to f.Limit documents by
	// their index with what matched (Index.Match).
	Unindexed(ctx context.Context, schema, limit int) ([]uuid.UUID, error)
	SetIndex(ctx context.Context, d Document, x Index) error
	IndexFailed(ctx context.Context, id uuid.UUID, at time.Time) error
	Find(ctx context.Context, f Found) ([]Hit, error)

	// Policy is the workspace's policy, the default until an admin set one.
	Policy(ctx context.Context) (Policy, error)
	// SetPolicy stores p while the stored one is at version from, else
	// ErrStale.
	SetPolicy(ctx context.Context, p Policy, from int) error

	// CreatedBy, CommitsBy and VersionsBy read what a person made, for their
	// export, commits and versions by document and version, up to limit
	// behind after (the zero value for the first).
	CreatedBy(ctx context.Context, person uuid.UUID) ([]Document, error)
	CommitsBy(ctx context.Context, person uuid.UUID, after Commit, limit int) ([]Commit, error)
	VersionsBy(ctx context.Context, person uuid.UUID, after Version, limit int) ([]Version, error)

	KeepStore
}

// KeepStore is what retention, erasures and legal holds need of the store.
type KeepStore interface {
	// LockHolds takes chat.HoldsLock shared until the transaction ends; a
	// document is locked before it. Only inside InTx.
	LockHolds(ctx context.Context) error
	// Expiring lists up to limit documents nobody changed since e.Before in
	// e.Channel, or anywhere for the zero id, by id behind after; none that is
	// its channel's document or was until e.Before.
	Expiring(ctx context.Context, e records.Expiry, after uuid.UUID, limit int) ([]uuid.UUID, error)
	// Prunable lists up to limit documents Prune removes something of, by
	// id behind after.
	Prunable(ctx context.Context, c Cut, after uuid.UUID, limit int) ([]uuid.UUID, error)
	// Prune removes what c cuts of a document: commits from the oldest on,
	// so no gap arises, but none a version was not looked at for (MarkSaved),
	// and versions but the newest, whose text is the current one until the
	// next is kept; automation's edits, waiting ones too, go as versions do.
	// Of a sealed document it removes, by the versions' time, the entries a
	// later snapshot without open objections covers, from the oldest on,
	// with the objections to them. Only inside InTx.
	Prune(ctx context.Context, id uuid.UUID, c Cut) error

	// Naming lists which of the documents ids name one of people as who
	// created or changed them, or sent a commit, wrote a version, sealed an
	// entry or is of an edit of them;
	// NamingAfter lists all that do, up to limit by id behind after.
	Naming(ctx context.Context, people, ids []uuid.UUID) ([]uuid.UUID, error)
	NamingAfter(ctx context.Context, people []uuid.UUID, after uuid.UUID, limit int) ([]uuid.UUID, error)
	// NamedPeople lists the accounts the store names, up to limit by id
	// behind after (identity.ErasedSweep).
	NamedPeople(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error)
	// ForgetPeople makes a document with its commits, versions, edits and
	// sealed entries name people no more, only inside InTx; ForgetSetters the
	// policy.
	ForgetPeople(ctx context.Context, id uuid.UUID, people []uuid.UUID) error
	ForgetSetters(ctx context.Context, people []uuid.UUID) error

	// SealedHistory lists what was sealed for a document, objections
	// included, by version and ref, up to limit behind after.
	SealedHistory(ctx context.Context, id uuid.UUID, after Entry, limit int) ([]Entry, error)

	// HeldChannels lists the conversations of channels with a document, and
	// those with one that names one of people, of the documents that lived
	// between from and to (zero for no bound).
	HeldChannels(ctx context.Context, channels, people []uuid.UUID, from, to time.Time) ([]uuid.UUID, error)
}

// EditStore keeps automation's edits (Edit). What writes works only inside
// InTx.
type EditStore interface {
	// Edits are a document's, the oldest first, without rejected ones; Edit
	// is one, ErrNotFound for none. Only EditsAfter and LastEdit know those
	// DeleteEdits kept for a hold.
	Edits(ctx context.Context, documentID uuid.UUID) ([]Edit, error)
	Edit(ctx context.Context, id uuid.UUID) (Edit, error)
	// InsertEdit answers ErrTaken for an id there is one of.
	InsertEdit(ctx context.Context, e Edit) error
	// AcceptEdit stores a suggestion as e, in effect; ErrNotFound when it
	// was decided already.
	AcceptEdit(ctx context.Context, e Edit) error
	// MoveEdits stores where edits stand at a later version; one that is
	// there already stays.
	MoveEdits(ctx context.Context, version int, edits []Edit) error
	// DeleteEdits removes edits and answers how many there were; held, a
	// legal hold covers their document, keeps them for its export and for
	// whom they name until Prune.
	DeleteEdits(ctx context.Context, ids []uuid.UUID, held bool) (int, error)
	// RejectEdit keeps of a suggestion that a person rejected it, its text
	// only with keepText; ErrNotFound when it was decided already.
	RejectEdit(ctx context.Context, id uuid.UUID, keepText bool) error
	// SuggestedIn is how many suggestions wait in a document, and how many
	// bytes of text they have.
	SuggestedIn(ctx context.Context, documentID uuid.UUID) (n, bytes int, err error)
	// EditsOver are a document's oldest edits in effect past keep, and those
	// behind bytes of newer ones, and its oldest rejected ones past keep, but
	// none rejected with its text.
	EditsOver(ctx context.Context, documentID uuid.UUID, keep, bytes int) ([]uuid.UUID, error)
	// LastEdit is when the newest edit of a document was made, zero for none.
	LastEdit(ctx context.Context, documentID uuid.UUID) (time.Time, error)
	// EditsAfter lists up to limit of a document, rejected ones too, by id
	// behind after, for a hold's export; EditsBy those a person asked for or
	// accepted, for theirs.
	EditsAfter(ctx context.Context, documentID, after uuid.UUID, limit int) ([]Edit, error)
	EditsBy(ctx context.Context, person, after uuid.UUID, limit int) ([]Edit, error)
	// Suggestions lists up to limit that wait in conversations, the oldest
	// first behind the one made at afterAt with afterID.
	Suggestions(ctx context.Context, channelIDs []uuid.UUID, afterAt time.Time, afterID uuid.UUID, limit int) ([]Edit, error)
}

// State is a document's text as stored: the editor's tree and the schema
// it is written in.
type State struct {
	Schema int
	Tree   jsontext.Value
}

// Chat is what the module needs of conversations. Each method acts for the
// caller in the context.
type Chat interface {
	// DocumentsChannel is a conversation whose documents the caller lists,
	// DocumentChannel that of a document, by its message, they read.
	DocumentsChannel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error)
	DocumentChannel(ctx context.Context, messageID uuid.UUID) (chat.ChannelView, error)
	// CanPost checks a post there: who may post writes documents.
	CanPost(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) error
	Post(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) (chat.MessageView, error)
	// Seal runs store for what the caller's device sealed in epoch for an
	// end-to-end encrypted conversation, while its group stays in that
	// epoch, once they may post there; else chat.ErrStaleEpoch. store learns
	// the generation the group is in.
	Seal(ctx context.Context, channelID uuid.UUID, epoch int64, store func(ctx context.Context, generation int32) error) error
	// MyChannels pages through the conversations the caller is in.
	MyChannels(ctx context.Context, after uuid.UUID, limit int, readableBy *uuid.UUID) (chat.Page[chat.ChannelView], error)
	// Autonomy is whether automation's edits there are in effect at once.
	Autonomy(ctx context.Context, channelID uuid.UUID) (identity.Autonomy, error)
	// MessagesByID are the messages of ids the caller reads, and the ids of
	// the others, at most chat.MaxMessagesByID.
	MessagesByID(ctx context.Context, ids []uuid.UUID) (views []chat.MessageView, unavailable []uuid.UUID, err error)
	// MentionWithin tells those whom by mentioned in the document of the
	// message, in the caller's transaction and for no caller of its own.
	MentionWithin(ctx context.Context, messageID, by uuid.UUID, tokens string) error
	// Remove deletes the message of a document that is gone in the
	// caller's transaction, whoever wrote it.
	Remove(ctx context.Context, messageID uuid.UUID) error
	// Tell sends the conversation's readers an event of what the caller
	// does there just now, by typing's rules: not stored, at most once per
	// every for the same key.
	Tell(ctx context.Context, channelID uuid.UUID, key string, every time.Duration, payload []byte) error
}

// Limiter counts a person's commits (module.Limiter, CommitLimiter).
type Limiter interface {
	Allow(ctx context.Context, key string) (allowed bool, retryAfter time.Duration, err error)
}

// Accounts tells people from agents; *identity.Service is one.
type Accounts interface {
	// PrincipalOf rebuilds a person as they sign in now.
	PrincipalOf(ctx context.Context, userID, keyID uuid.UUID) (identity.Principal, error)
	Kinds(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error)
}

// Audit records what people and admins do; *audit.Service is one.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}
