// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasets

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Store keeps the data sets, their rows and who fills them;
// internal/postgres implements it.
type Store interface {
	// InTx runs fn with a Store whose writes commit together or not at all.
	InTx(ctx context.Context, fn func(context.Context, Store) error) error
	// Emit writes a realtime event; only inside InTx, as its last writes.
	Emit(ctx context.Context, e Event) error
	// LockHolds takes chat.HoldsLock shared until the transaction ends,
	// before what the holds keep is read.
	LockHolds(ctx context.Context) error

	SetStore
	RowStore
	FillerStore
	PersonalStore

	// Policy is the workspace's policy, the default until an admin set one.
	Policy(ctx context.Context) (Policy, error)
	// SetPolicy stores p while the stored one is at version from, else
	// ErrStale.
	SetPolicy(ctx context.Context, p Policy, from int) error
}

// SetStore keeps the data sets themselves.
type SetStore interface {
	// Insert stores a new data set unless its channel holds limit already:
	// then ErrConflict, also when two are created at once. Only inside InTx.
	Insert(ctx context.Context, d DataSet, limit int) error
	// EmptyTwin is a data set without rows in d's channel, by its creator,
	// with its name, columns, key and audience, ErrNotFound for none. No
	// other is created there until the transaction ends. Only inside InTx.
	EmptyTwin(ctx context.Context, d DataSet) (DataSet, error)
	// DataSet reads one, Lock inside InTx for a change of it or its rows;
	// ErrNotFound for none.
	DataSet(ctx context.Context, id uuid.UUID) (DataSet, error)
	Lock(ctx context.Context, id uuid.UUID) (DataSet, error)
	// Of lists up to limit of a channel's, the newest first, behind the
	// cursor before (zero for the first page).
	Of(ctx context.Context, channelID, before uuid.UUID, limit int) ([]DataSet, error)
	// Update stores a locked one's name, columns, settings, WidenedAt and
	// version.
	Update(ctx context.Context, d DataSet) error
	// Delete removes one with its rows and fillers.
	Delete(ctx context.Context, id uuid.UUID) error
	// MarkWritten stores when rows were written (WrittenAt, Minute, Writes),
	// which ends the failure; MarkFailed the failure; ClearWritten that no
	// rows are left.
	MarkWritten(ctx context.Context, d DataSet) error
	MarkFailed(ctx context.Context, id uuid.UUID, f Failure) error
	ClearWritten(ctx context.Context, id uuid.UUID) error
	// Agree keeps a reader's agreement to a source by its fingerprint,
	// Agreement reads it: empty for none.
	Agree(ctx context.Context, id, person uuid.UUID, source string, at time.Time) error
	Agreement(ctx context.Context, id, person uuid.UUID) (string, error)
}

// RowStore keeps the rows. Ids are in the order of writing.
type RowStore interface {
	// Rows lists up to limit, the last written first, behind the cursor
	// before (zero for the first page); CountRows counts those of each.
	Rows(ctx context.Context, id, before uuid.UUID, limit int) ([]Row, error)
	CountRows(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]int, error)
	HasRow(ctx context.Context, rowID uuid.UUID) (bool, error)
	InsertRows(ctx context.Context, rows []Row) error
	// RowsOfKeys are the rows of those keys, RowsPast those beyond the
	// newest keep, RowsNotBy all but those of a person's rights (zero: all);
	// the last two up to limit.
	RowsOfKeys(ctx context.Context, id uuid.UUID, keys []string) ([]Row, error)
	RowsPast(ctx context.Context, id uuid.UUID, keep, limit int) ([]Row, error)
	RowsNotBy(ctx context.Context, id, person uuid.UUID, limit int) ([]Row, error)
	DeleteRows(ctx context.Context, ids []uuid.UUID) error
	// Keep copies rows for the legal hold that covers them.
	Keep(ctx context.Context, rows []KeptRow) error
}

// FillerStore keeps which workflows fill a data set.
type FillerStore interface {
	Fillers(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]Filler, error)
	// Filler is one, locked; false for none. Only inside InTx.
	Filler(ctx context.Context, id, workflowID uuid.UUID) (Filler, bool, error)
	// FilledBy lists the data sets a workflow fills.
	FilledBy(ctx context.Context, workflowID uuid.UUID) ([]uuid.UUID, error)
	// Connect makes a workflow fill exactly the data sets ids; the ones it
	// is new to with owner's agreement from at. The others stay as they
	// are, but for those another agreed to: they are detached, and what
	// waits for them goes.
	Connect(ctx context.Context, workflowID, owner uuid.UUID, ids []uuid.UUID, at time.Time) error
	// Attach stores the owner's agreement, from at unless they agreed
	// already; false for no such filler.
	Attach(ctx context.Context, id, workflowID, owner uuid.UUID, at time.Time) (bool, error)
	// Detach takes every agreement away but except's (zero: every one).
	Detach(ctx context.Context, id, except uuid.UUID) error
	// SetPending keeps the first write that waits, nil for none.
	SetPending(ctx context.Context, id, workflowID uuid.UUID, p *Pending) error
	// ExpirePending ends, as rejected, those that wait since before a time, in one
	// channel unless it is zero, but for what held covers. It returns the
	// channels they were in.
	ExpirePending(ctx context.Context, before time.Time, channelID uuid.UUID, held records.HeldScope) ([]uuid.UUID, error)
	// Pending lists up to limit writes that wait, of one channel unless it
	// is zero, the oldest first, behind the cursor; PendingByID is one.
	Pending(ctx context.Context, channelID uuid.UUID, afterAt time.Time, after uuid.UUID, limit int) ([]Waiting, error)
	PendingByID(ctx context.Context, id uuid.UUID) (Waiting, error)
	// Decide ends one with a person's answer; false when it is gone.
	Decide(ctx context.Context, id uuid.UUID, accepted bool) (bool, error)
}

// PersonalStore is what exports, erasure, retention and legal holds read
// and remove.
type PersonalStore interface {
	CreatedBy(ctx context.Context, person uuid.UUID) ([]DataSet, error)
	RowsBy(ctx context.Context, person, after uuid.UUID, limit int) ([]Row, error)
	// Forget makes everything but the rows, written and waiting, name a
	// person no more; ForgetWriters those outside the channels held. Only
	// inside InTx.
	Forget(ctx context.Context, person uuid.UUID) error
	ForgetWriters(ctx context.Context, people, held []uuid.UUID) error
	// NamedPeople lists the accounts data sets and rows, written and
	// waiting, name, by id after the cursor.
	NamedPeople(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error)
	// Expiring lists rows written before a time, in one channel unless it
	// is zero, by id after the cursor, locked.
	Expiring(ctx context.Context, before time.Time, channelID, after uuid.UUID, limit int) ([]KeptRow, error)
	// HeldRows lists what a hold covers of a channel, by id after the
	// cursor; HeldChannels where it may cover rows; ReleaseKept removes the
	// copies outside scope.
	HeldRows(ctx context.Context, q HeldQuery, after uuid.UUID, limit int) ([]KeptRow, error)
	HeldChannels(ctx context.Context, scope records.HeldScope) ([]uuid.UUID, error)
	ReleaseKept(ctx context.Context, scope records.HeldScope) error
}

// Chat is what the module needs of channels. Unless it says otherwise a
// method acts for the caller in the context.
type Chat interface {
	// DocumentsChannel is a channel the caller reads as a whole, never an
	// agent there by an invocation alone.
	DocumentsChannel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error)
	// CanPost checks a post there: who may post writes data sets.
	CanPost(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) error
	Autonomy(ctx context.Context, channelID uuid.UUID) (identity.Autonomy, error)
	// Readable, InGroups and MemberIDs check no caller.
	Readable(ctx context.Context, person, channelID uuid.UUID) error
	InGroups(ctx context.Context, person uuid.UUID, groups []uuid.UUID) (bool, error)
	MemberIDs(ctx context.Context, channelID uuid.UUID) ([]uuid.UUID, error)
}

// Limiter counts a reader's calls of tools (module.Limiter, SourceLimiter).
type Limiter interface {
	Allow(ctx context.Context, key string) (allowed bool, retryAfter time.Duration, err error)
}

// Accounts tells people from agents; *identity.Service is one.
type Accounts interface {
	Kinds(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error)
}

// Holds is chat's answer on what the legal holds in force keep, asked
// under chat.HoldsLock (Store.LockHolds); chat's records.Service is one.
type Holds interface {
	HeldScope(ctx context.Context) (records.HeldScope, error)
}

// Audit records what people and admins do; *audit.Service is one.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}
