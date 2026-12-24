// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"context"
	"encoding/json/jsontext"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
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
	// ByMessage reports whether a document has this message.
	ByMessage(ctx context.Context, messageID uuid.UUID) (bool, error)
	// Of lists up to limit of a conversation's documents, the newest first,
	// behind the cursor before (zero for the first page).
	Of(ctx context.Context, channelID, before uuid.UUID, limit int) ([]Document, error)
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
	// one that is there already stays. Both only inside InTx. DeleteComments drops
	// those of messages that are gone.
	Comments(ctx context.Context, id uuid.UUID) ([]Comment, error)
	InsertComment(ctx context.Context, c Comment) error
	MoveComments(ctx context.Context, version int, comments []Comment) error
	DeleteComments(ctx context.Context, messageIDs []uuid.UUID) error

	EditStore

	// Policy is the workspace's policy, the default until an admin set one.
	Policy(ctx context.Context) (Policy, error)
	// SetPolicy stores p while the stored one is at version from, else
	// ErrStale.
	SetPolicy(ctx context.Context, p Policy, from int) error

	// CreatedBy and CommitsBy read what a person made, for their export, the
	// commits by document and version, up to limit behind after (the zero
	// Commit for the first); ErasePerson makes documents, commits and edits name them no more.
	CreatedBy(ctx context.Context, person uuid.UUID) ([]Document, error)
	CommitsBy(ctx context.Context, person uuid.UUID, after Commit, limit int) ([]Commit, error)
	ErasePerson(ctx context.Context, person uuid.UUID) error
}

// EditStore keeps automation's edits (Edit). What writes works only inside
// InTx.
type EditStore interface {
	// Edits are a document's, the oldest first, without rejected ones; Edit
	// is one, ErrNotFound for none.
	Edits(ctx context.Context, documentID uuid.UUID) ([]Edit, error)
	Edit(ctx context.Context, id uuid.UUID) (Edit, error)
	// InsertEdit answers ErrKept for an id there is one of.
	InsertEdit(ctx context.Context, e Edit) error
	// AcceptEdit stores a suggestion as e, in effect; ErrNotFound when it
	// was decided already.
	AcceptEdit(ctx context.Context, e Edit) error
	// MoveEdits stores where edits stand at a later version; one that is
	// there already stays.
	MoveEdits(ctx context.Context, version int, edits []Edit) error
	// DeleteEdits removes edits and answers how many there were.
	DeleteEdits(ctx context.Context, ids []uuid.UUID) (int, error)
	// RejectEdit keeps of a suggestion that a person rejected it and nothing
	// of its text; ErrNotFound when it was decided already.
	RejectEdit(ctx context.Context, id uuid.UUID) error
	// SuggestedIn is how many suggestions wait in a document, and how many
	// bytes of text they have.
	SuggestedIn(ctx context.Context, documentID uuid.UUID) (n, bytes int, err error)
	// TrimEdits removes a document's oldest edits in effect past keep, and
	// those behind bytes of newer ones, and its oldest rejected ones past
	// keep.
	TrimEdits(ctx context.Context, documentID uuid.UUID, keep, bytes int) error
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
