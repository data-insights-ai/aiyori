// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package holds is the holds module's domain (ADR 0018,
// docs/adr/0023-legal-hold-and-ediscovery.md): legal holds, which keep
// what a matter covers whatever retention, an erasure or a deletion would
// remove. A hold names custodians (people), channels and an optional time
// range, never a query. Only a compliance account creates, changes or
// releases one, always with a reason, and every step is audited. Chat
// keeps what the holds in force cover (Service.Held, the chat.Holds and
// compliance.Hold port). The export of a hold is the part
// internal/export.
package holds

import (
	"errors"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// ModuleName is the module's name: its schema, fragment and settings.
const ModuleName = "holds"

// The bounds of a hold.
const (
	MaxMatter      = 200
	MaxDescription = 4000
	MaxReason      = 1000
	// MaxNamed is the most custodians, and the most channels, one hold
	// names.
	MaxNamed = 500
)

// Hold is one legal hold.
type Hold struct {
	ID          uuid.UUID
	Matter      string
	Description string
	Custodians  []Custodian
	Channels    []uuid.UUID
	// From and To bound the messages it keeps, [From, To); zero is open.
	From, To   time.Time
	CreatedBy  uuid.UUID
	CreatedAt  time.Time
	UpdatedAt  time.Time
	ReleasedBy uuid.UUID
	ReleasedAt time.Time
	// Version counts its changes; an update names the one it read.
	Version int
}

// Active reports whether the hold is in force.
func (h Hold) Active() bool { return h.ReleasedAt.IsZero() }

// Rule is what the hold keeps, as chat applies it.
func (h Hold) Rule() chat.Hold {
	ids := make([]uuid.UUID, len(h.Custodians))
	for i, c := range h.Custodians {
		ids[i] = c.PersonID
	}
	return chat.Hold{ID: h.ID, Channels: h.Channels, Custodians: ids, From: h.From, To: h.To}
}

// Custodian is a person a hold covers, with the name and address it
// recorded when it named them; both are empty once the person was erased
// after the hold's release.
type Custodian struct {
	PersonID uuid.UUID
	Name     string
	Email    string
}

// Definition is what a hold covers, as a compliance account writes it.
type Definition struct {
	Matter      string
	Description string
	Custodians  []uuid.UUID
	Channels    []uuid.UUID
	From, To    time.Time
}

// check reports what is wrong with d, if anything.
func (d Definition) check() error {
	switch {
	case d.Matter == "" || len([]rune(d.Matter)) > MaxMatter:
		return invalid("matter: 1 to 200 characters")
	case len([]rune(d.Description)) > MaxDescription:
		return invalid("description: at most 4000 characters")
	case len(d.Custodians) == 0 && len(d.Channels) == 0:
		return invalid("a hold names at least one custodian or channel")
	case len(d.Custodians) > MaxNamed || len(d.Channels) > MaxNamed:
		return invalid("at most 500 custodians and 500 channels")
	case !d.From.IsZero() && !d.To.IsZero() && !d.From.Before(d.To):
		return invalid("from: before to")
	case hasDuplicates(d.Custodians) || hasDuplicates(d.Channels):
		return invalid("a custodian or channel named twice")
	}
	return nil
}

func hasDuplicates(ids []uuid.UUID) bool {
	sorted := slices.SortedFunc(slices.Values(ids), uuid.UUID.Compare)
	return len(slices.Compact(sorted)) != len(ids)
}

// CheckReason checks the reason every step of a hold gives, the export
// part's too.
func CheckReason(reason string) error {
	if reason == "" || len([]rune(reason)) > MaxReason {
		return invalid("reason: 1 to 1000 characters")
	}
	return nil
}

// Settings are the organization's for holds.
type Settings struct {
	// EncryptedChannelsForbidden forbids new end-to-end encrypted channels
	// while a hold is active (docs/adr/0006-end-to-end-encryption.md): a
	// hold keeps only their ciphertext.
	EncryptedChannelsForbidden bool
	UpdatedBy                  uuid.UUID
	UpdatedAt                  time.Time
}

// Step is one step of a hold or of its settings with the reason its
// compliance account gave, kept with the hold rather than in the audit
// log, which admins read: the audit entry names the step by its ID.
type Step struct {
	ID uuid.UUID
	// HoldID is the hold; zero for a change of the settings.
	HoldID uuid.UUID
	Action StepAction
	// ActorID is who took it; zero once erased.
	ActorID uuid.UUID
	Reason  string
	// ExportID is the export an export's step is about.
	ExportID uuid.UUID
	At       time.Time
}

// StepAction is what a step did.
type StepAction string

// The steps.
const (
	StepCreated          StepAction = "created"
	StepUpdated          StepAction = "updated"
	StepReleased         StepAction = "released"
	StepExportRequested  StepAction = "exportRequested"
	StepExportDownloaded StepAction = "exportDownloaded"
	StepSettingsUpdated  StepAction = "settingsUpdated"
)

// MaxSteps bounds a list of steps, newest first.
const MaxSteps = 200

// The errors of the module.
var (
	ErrNotFound     = errors.New("holds: not found")
	ErrForbidden    = errors.New("holds: only a compliance account manages legal holds")
	ErrInvalidInput = errors.New("holds: invalid input")
	// ErrConflict is a change of a hold that changed meanwhile or was
	// released.
	ErrConflict = errors.New("holds: the hold changed or was released")
)

type invalidError string

func (e invalidError) Error() string { return "holds: invalid input: " + string(e) }
func (invalidError) Unwrap() error   { return ErrInvalidInput }

func invalid(msg string) error { return invalidError(msg) }
