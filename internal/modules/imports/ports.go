// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package imports

import (
	"context"
	"log/slog"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat/importing"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/mattermost"
)

// Object is one imported object: its key in the source, under the
// namespace of its team, and the id it has here.
type Object struct {
	Namespace string
	Kind      string
	Key       string
	TargetID  uuid.UUID
	RunID     uuid.UUID
}

// Given is a reaction (What its emoji) or an acknowledgement (What
// givenAck) an import gave a message it made, by person (steps/given.go).
type Given struct {
	MessageID, UserID uuid.UUID
	What              string
	RunID             uuid.UUID
}

// The kinds of objects.
const (
	KindPerson  = "user"
	KindChannel = "channel"
	KindDirect  = "direct"
	KindMessage = "message"
	// KindSettings records a person's own settings brought over (steps/own.go).
	KindSettings = "settings"
)

// Store keeps the runs, their problems and the imported objects in the
// schema imports; internal/modules/imports/internal/postgres implements it. A lookup that
// finds nothing returns ErrNotFound.
type Store interface {
	// InTx runs fn with a Store whose writes, events and jobs commit
	// together.
	InTx(ctx context.Context, fn func(context.Context, Store) error) error
	// InsertRun stores a run as it starts: its state, failure, times,
	// creator and archive. ErrConflict while another run holds an archive.
	InsertRun(ctx context.Context, r Run) error
	Run(ctx context.Context, id uuid.UUID) (Run, error)
	RunForUpdate(ctx context.Context, id uuid.UUID) (Run, error)
	// Runs lists runs newest first, older than before (uuid.Max for the newest).
	Runs(ctx context.Context, before uuid.UUID, limit int) ([]Run, error)
	// SaveRun writes everything of r but its id, creation and problems
	// (AddProblems); the creator is the admin who started it last.
	SaveRun(ctx context.Context, r Run) error
	DeleteRun(ctx context.Context, id uuid.UUID) error
	// Uploading says that the run still uploads at at; ErrNotFound when it
	// is gone or uploads no more.
	Uploading(ctx context.Context, id uuid.UUID, at time.Time) error
	// AddProblems stores problems once each and returns how many were new.
	AddProblems(ctx context.Context, runID uuid.UUID, ps []Problem) (int, error)
	// Problems lists a run's first problems by line.
	Problems(ctx context.Context, runID uuid.UUID, limit int) ([]Problem, error)
	// Objects returns the targets of the keys of a kind that are imported.
	Objects(ctx context.Context, namespace, kind string, keys []string) (map[string]uuid.UUID, error)
	// RunObjects returns the targets of a kind the run recorded first.
	RunObjects(ctx context.Context, namespace, kind string, runID uuid.UUID) ([]uuid.UUID, error)
	// PutObject records o; an object of the key that exists stays.
	PutObject(ctx context.Context, o Object) error
	// Targets lists the targets of the namespace's objects of the kinds.
	Targets(ctx context.Context, namespace string, kinds []string) ([]uuid.UUID, error)
	// ObjectsOf lists the objects an account is the target of; ForgetTarget
	// deletes them, what imports gave by the account (Given) and the people
	// of runs mapped to it; ForgetCreator drops the account from the runs
	// it made.
	ObjectsOf(ctx context.Context, targetID uuid.UUID) ([]Object, error)
	ForgetTarget(ctx context.Context, targetID uuid.UUID) error
	ForgetCreator(ctx context.Context, userID uuid.UUID) error
	// GivenTo lists what imports gave a message; PutGiven records more,
	// at one write, a record there staying; ForgetGiven forgets what they
	// gave the messages; GivenMessages pages through the messages they
	// gave to, by id after after.
	GivenTo(ctx context.Context, messageID uuid.UUID) ([]Given, error)
	PutGiven(ctx context.Context, given []Given) error
	ForgetGiven(ctx context.Context, messageIDs []uuid.UUID) error
	GivenMessages(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error)
	// ArchivesBefore lists the runs not done whose archive is kept and
	// that changed last before t.
	ArchivesBefore(ctx context.Context, t time.Time) ([]Run, error)
	// Updated tells the admins that a run changed (import.updated); in InTx.
	Updated(ctx context.Context, runID uuid.UUID) error
	// Enqueue queues the next step of a run, once while one waits; in InTx.
	Enqueue(ctx context.Context, runID uuid.UUID) error
}

// Blobs is the api's encrypted blob store, which holds the archives.
type Blobs = mattermost.Blobs

// People is what the import needs of identity.
type People interface {
	ImportPerson(ctx context.Context, id uuid.UUID, email, displayName string, disabled bool) (uuid.UUID, bool, error)
	ImportRemoved(ctx context.Context, id uuid.UUID) error
	ImportBot(ctx context.Context, id uuid.UUID, displayName string, by uuid.UUID) error
	// ImportUnclaimed reports whether a person's account never had a way
	// in (no passkey, sign-on link or session).
	ImportUnclaimed(ctx context.Context, id uuid.UUID) (bool, error)
}

// Mapping keeps where the people of a run go; internal/people answers it.
type Mapping interface {
	// Keep records the people analysis read, each with a suggestion; a
	// person recorded already stays as they are.
	Keep(ctx context.Context, runID uuid.UUID, people []Arrival) error
	// Recheck skips each person preselected for an account that is no
	// longer an enabled member's, which no admin chose, and counts them.
	Recheck(ctx context.Context, runID uuid.UUID) (int, error)
	// Choice is where a person goes, its account checked again unless
	// they are kept:
	// ErrNotFound when the run has none, ErrTargetGone for an account an
	// admin chose that no person may go to any more, ErrConfirm, after a
	// Recheck, for a preselected one that is no longer an enabled member's.
	Choice(ctx context.Context, runID uuid.UUID, username string) (Choice, error)
	// MayOwn reports whether the person may own the channels the archive
	// says: a new account, or one an admin chose.
	MayOwn(ctx context.Context, runID uuid.UUID, username string) (bool, error)
	// Imported keeps where a person the run imported went; again is a no-op.
	Imported(ctx context.Context, runID uuid.UUID, username string) error
	// Forget deletes the people of a run that is done or whose archive is
	// gone; the objects keep what it chose.
	Forget(ctx context.Context, runID uuid.UUID) error
}

// Chats is what the import needs of chat.
type Chats interface {
	ImportChannel(ctx context.Context, in importing.ImportedChannel) (bool, error)
	ImportDirect(ctx context.Context, people []uuid.UUID, createdBy uuid.UUID, at time.Time) (uuid.UUID, bool, error)
	ImportMembers(ctx context.Context, channelID uuid.UUID, members []importing.ImportedMember, at time.Time) (int, error)
	ImportMessage(ctx context.Context, in importing.ImportedMessage) (importing.ImportResult, error)
	ImportFavorites(ctx context.Context, userID uuid.UUID, channelIDs []uuid.UUID) error
	ImportFollowers(ctx context.Context, rootID uuid.UUID, people []uuid.UUID, readTo uuid.UUID) error
	FinishImport(ctx context.Context, channelIDs []uuid.UUID) error
	// Gone are those of ids whose message is no more or deleted.
	Gone(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
}

// Emoji adds an archive's custom emoji: the emoji module's Import.
type Emoji interface {
	Import(ctx context.Context, in emoji.Imported) (bool, error)
}

// Audit records the run's one entry.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}

// Ports are what the service is built on. Detect names a file's type
// from its first bytes (HTTP's sniffing algorithm, wired in internal/app).
type Ports struct {
	Store   Store
	Blobs   Blobs
	People  People
	Mapping Mapping
	Chats   Chats
	Emoji   Emoji
	Audit   Audit
	Own     Own
	Detect  func([]byte) string
	Now     func() time.Time
	Log     *slog.Logger // none: nothing is logged
}

// Own sets what is a person's own in Aiyori from what they had in the
// source: preferences, avatar and notification settings, each only while
// it is still at its default (an avatar while there is none), so what a
// person chose in Aiyori stays and a run again undoes nothing. The wire
// joins identity's people and pictures and notify's preferences.
type Own interface {
	ImportPreferences(ctx context.Context, userID uuid.UUID, p identity.Preferences) error
	ImportAvatar(ctx context.Context, userID uuid.UUID, contentType string, image []byte) error
	ImportNotifications(ctx context.Context, userID uuid.UUID, level string, keywords []string) error
	ImportConversationNotifications(ctx context.Context, userID, channelID uuid.UUID, level string, muted bool) error
	// ImportStatus tells nobody; StatusesImported tells the watchers of
	// those a step set it for.
	ImportStatus(ctx context.Context, userID uuid.UUID, emoji, text string, until *time.Time) (bool, error)
	StatusesImported(ctx context.Context, ids []uuid.UUID) error
}
