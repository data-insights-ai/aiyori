// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package imports brings an organization's history from Mattermost into
// Aiyori (V2-18): an admin uploads a bulk export, the api reads it as
// untrusted input in the background, and once the admin picks a team it
// becomes this organization through the services of identity and chat.
// Every object keeps its key in the source (imports.objects), so a run
// that stopped goes on where it was and a run again makes nothing twice.
// The module sits above identity and chat and below compliance, which
// asks it for a person's data.
package imports

import (
	"errors"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/mattermost"
)

// State is where an import is.
type State string

// The states: uploading while the archive is stored, analyzing while it
// is read, ready for an admin to pick a team, importing, done, or failed
// with its Failure.
const (
	StateUploading State = "uploading"
	StateAnalyzing State = "analyzing"
	StateReady     State = "ready"
	StateImporting State = "importing"
	StateDone      State = "done"
	StateFailed    State = "failed"
)

// Running reports whether a job works the import.
func (s State) Running() bool { return s == StateAnalyzing || s == StateImporting }

// busy reports whether a request or a job works the import, which then
// shows as interrupted once it went quiet.
func (s State) busy() bool { return s.Running() || s == StateUploading }

// Failure is why an import failed.
type Failure string

// The failures: of the archive (too large, no zip, too many files, a name
// that leaves it, a zip bomb, no JSONL, too many lines, not version 1, no
// team), interrupted, a run whose job ended without a word (the api
// stopped), which a start goes on with, and expired, a run not finished
// within ArchiveDays, whose archive the sweep deleted, and copyTooSlow, a
// JSONL file whose copy a step could no longer take further within the
// step budget, and peopleChanged, a run that met an account it was
// preselected for that is no longer an enabled member's: ready again,
// for an admin to confirm its people, and a start goes on with it, and
// archiveChanged, an archive that changed, was cut short, is gone or no
// longer authenticates since it was stored (mattermost.Changed).
const (
	FailureTooLarge       Failure = "tooLarge"
	FailureNotZip         Failure = mattermost.FailureNotZip
	FailureTooManyEntries Failure = mattermost.FailureTooManyEntries
	FailureUnsafePath     Failure = mattermost.FailureUnsafePath
	FailureExpandsTooFar  Failure = mattermost.FailureExpandsTooFar
	FailureNoJSONL        Failure = mattermost.FailureNoJSONL
	FailureTooManyLines   Failure = "tooManyLines"
	FailureVersion        Failure = "version"
	FailureNoTeam         Failure = "noTeam"
	FailureInterrupted    Failure = "interrupted"
	FailureExpired        Failure = "expired"
	FailureCopyTooSlow    Failure = "copyTooSlow"
	FailurePeopleChanged  Failure = "peopleChanged"
	FailureArchiveChanged Failure = mattermost.FailureChanged
)

// Skip is why a line, or an object of it, was skipped, or, for
// SkipUnresolvedMention, what of a line that was imported stayed text.
type Skip string

// The reasons a line or an object is skipped.
const (
	SkipMalformed         Skip = "malformed"
	SkipUnknownType       Skip = "unknownType"
	SkipInvalid           Skip = "invalid"
	SkipUnknownPerson     Skip = "unknownPerson"
	SkipUnknownChannel    Skip = "unknownChannel"
	SkipBotNotConfirmed   Skip = "botNotConfirmed"
	SkipMissingFile       Skip = "missingFile"
	SkipFileTooLarge      Skip = "fileTooLarge"
	SkipUnknownEmoji      Skip = "unknownEmoji"
	SkipTooLong           Skip = "tooLong"
	SkipUnresolvedMention Skip = "unresolvedMention"
	SkipDeletedSince      Skip = "deletedSince"
)

// Problem is one skipped line or object, by its line of the JSONL file;
// Name names the object where the reason has one (the mention of
// SkipUnresolvedMention), never with the line's text.
type Problem struct {
	Line   int
	Reason Skip
	Name   string
}

// Team is a team of the archive.
type Team struct{ Name, DisplayName string }

// Bot is a bot of the archive.
type Bot struct{ Username, DisplayName string }

// Counts are what a run created; an object that existed counts as none.
type Counts struct {
	People, Matched, Removed, Bots, Channels, Conversations, Messages, Reactions, Pins, Saved, Files, Emoji, Skipped int
	// UnresolvedMentions are the @names that stayed text (SkipUnresolvedMention),
	// which skip nothing.
	UnresolvedMentions int
}

// Add adds what o counted to c.
func (c *Counts) Add(o Counts) {
	c.People += o.People
	c.Matched += o.Matched
	c.Removed += o.Removed
	c.Bots += o.Bots
	c.Channels += o.Channels
	c.Conversations += o.Conversations
	c.Messages += o.Messages
	c.Reactions += o.Reactions
	c.Pins += o.Pins
	c.Saved += o.Saved
	c.Files += o.Files
	c.Emoji += o.Emoji
	c.Skipped += o.Skipped
	c.UnresolvedMentions += o.UnresolvedMentions
}

// Run is one import: its archive, what the archive holds and how far it
// came. Problems lists the first MaxProblemsShown.
type Run struct {
	ID          uuid.UUID
	State       State
	Failure     Failure
	CreatedAt   time.Time
	UpdatedAt   time.Time
	CreatedBy   *uuid.UUID
	FinishedAt  *time.Time
	ArchiveSize int64
	// Archived is whether the blob store holds the archive, one object;
	// false once it is gone.
	Archived bool
	// JSONLSize is how much of the JSONL file, inflated, is copied into
	// parts of its own, and JSONLCopied whether all of it is: the passes
	// read the lines from those parts, at Offset, which a step that
	// stops goes on from.
	JSONLSize     int64
	JSONLCopied   bool
	Offset        int64
	Teams         []Team
	Bots          []Bot
	Team          string
	ConfirmedBots []string
	LinesDone     int
	LinesTotal    int
	Counts        Counts
	Problems      []Problem
}

// Namespace keeps a team's objects apart from another team's, so a run
// again, or a newer export of the same team, finds the same objects.
func (r Run) Namespace() string { return "mattermost/" + r.Team }

// Settings are the bounds of an archive (IMPORT_* in
// docs/reference/configuration.md) and how long one step of a job runs.
type Settings struct {
	MaxArchiveSize int64
	MaxEntries     int
	MaxLines       int
	MaxExpanded    int64
	// MaxJSONL bounds the inflated JSONL file, which a run copies into
	// blobs of its own: a step that goes on with the copy inflates what is
	// copied again, which must stay well inside the step budget.
	MaxJSONL   int64
	StepBudget time.Duration
	// StalledAfter is how long a running import may go without a step
	// before it counts as interrupted.
	StalledAfter time.Duration
	// ArchiveDays is how long the archive of an import that is not done
	// is kept before the sweep deletes it.
	ArchiveDays int
}

// DefaultSettings are the bounds without configuration.
var DefaultSettings = Settings{
	MaxArchiveSize: 2 << 30, MaxEntries: 100_000, MaxLines: 5_000_000, MaxExpanded: 16 << 30, MaxJSONL: 4 << 30,
	StepBudget: 40 * time.Second, StalledAfter: 5 * time.Minute, ArchiveDays: 7,
}

// Fixed bounds: the largest archive any setting allows and the operator's
// upload from the host takes (the proxy's body limit holds the same;
// DefaultSettings take 2 GiB), the longest line and the problems a run
// shows.
const (
	MaxArchiveSize   = 8 << 30
	MaxLineSize      = mattermost.MaxLineSize
	MaxProblemsShown = 100
)

// Errors of the service.
var (
	ErrNotFound     = errors.New("imports: not found")
	ErrForbidden    = errors.New("imports: forbidden")
	ErrInvalidInput = errors.New("imports: invalid input")
	ErrConflict     = errors.New("imports: conflict")
	ErrTooLarge     = mattermost.ErrTooLarge
	// ErrConfirm: an account a person was preselected for is no longer an
	// enabled member's; an admin confirms the people first.
	ErrConfirm = errors.New("imports: people to confirm")
	// ErrTargetGone: the account an admin chose for a person is no longer
	// one a person may go to.
	ErrTargetGone = errors.New("imports: account gone")
)

// Action is where an imported person goes.
type Action string

// The actions: an existing account, a new account, or none (skip), whose
// messages stay under a removed account.
const (
	ActionAccount Action = "account"
	ActionNew     Action = "new"
	ActionSkip    Action = "skip"
)

// Choice is where an imported person goes: AccountID names the account
// of ActionAccount.
type Choice struct {
	Action    Action
	AccountID uuid.UUID
}

// Arrival is a person of an archive as analysis reads them, with the
// account an earlier run of one of their teams recorded, if any.
type Arrival struct {
	Username    string
	Email       string
	DisplayName string
	Teams       []string
	Deactivated bool
	Recorded    uuid.UUID
}
