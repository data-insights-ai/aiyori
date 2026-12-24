// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package workflows is the workflows module (docs/adr/0037-workflows.md,
// docs/adr/0018-feature-modules.md): a workflow is one trigger and a list
// of steps that acts for its owner, within the owner's rights. This
// package is its facade: the workflows of channels, their versions and the
// catalog of kinds. The definition's check is internal/definition.
package workflows

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// ModuleName is the module's name: its schema, fragment and kill switch.
const ModuleName = "workflows"

// Scope is whose a workflow is.
type Scope string

// The scopes (docs/explanation/workflows.md, "Who creates, sees and runs").
const (
	// ScopeChannel is a channel's workflow: its owners manage it and its
	// side pays.
	ScopeChannel Scope = "channel"
	// ScopeWorkspace is the admins' workflow whose place is a label: it
	// runs in every channel with that label, each run in one of them,
	// whose side pays and whose limits and autonomy hold (docs/explanation/workflows.md, "A
	// label as a place"). It has no owner and no channel of its own.
	ScopeWorkspace Scope = "workspace"
	// ScopePerson is a person's own workflow: only they create, see and
	// change it, it acts as them wherever they may act, every effect
	// marked as automation on their behalf, and the personal side pays.
	// It has no channel; its runs belong to the person, and it is erased
	// with their account.
	ScopePerson Scope = "person"
)

// MaxNameLen is the longest name, in characters.
const MaxNameLen = 80

// CheckName is the problem of a workflow's name, at /name: 1 to
// MaxNameLen characters besides the spaces around them. A template's
// workflow part is held to it too (docs/explanation/templates.md).
func CheckName(name string) []Problem {
	if n := utf8.RuneCountInString(strings.TrimSpace(name)); n == 0 || n > MaxNameLen {
		return []Problem{problem("/name", definition.CodeName, definition.Params{"max": MaxNameLen})}
	}
	return nil
}

// Workflow is a workflow at its latest version.
type Workflow struct {
	ID    uuid.UUID
	Scope Scope
	// ChannelID is a channel's workflow's channel. A workspace workflow has
	// none, but as the engine and a channel's list see it in one labeled
	// channel (InChannel), where it is that channel. A person's workflow
	// has none at all.
	ChannelID uuid.UUID
	// LabelID is a workspace workflow's place: every channel with the
	// label (chat's labels); zero for a channel's workflow.
	LabelID uuid.UUID
	// OwnerID is the person it acts for; zero once they were erased, which
	// pauses it until someone resumes it and becomes its owner. A
	// workspace workflow has none: it acts as its own account, within
	// what the channels' owners let in by putting the label on. A
	// person's workflow's is its person, for as long as it exists.
	OwnerID uuid.UUID
	// WrittenBy is who wrote the version stored with it (Store.Insert):
	// its owner, or the admin who wrote a workspace workflow.
	WrittenBy uuid.UUID
	// AccountID is the service account it posts as, made at its first post;
	// zero until then.
	AccountID  uuid.UUID
	Name       string
	Enabled    bool
	Version    int
	Definition []byte
	// Autonomy is the workflow's own: act follows the autonomy of the
	// channel a run writes in, propose makes what it writes a proposal
	// there whatever that says (docs/explanation/workflows.md, "Autonomy").
	Autonomy identity.Autonomy
	// PausedReason is why the engine paused it (PauseFailures, a run's
	// error code), kept while it stays disabled; empty while enabled or
	// after a person enabled or disabled it.
	PausedReason string
	// CopyLimits: the upgrade copied it from an integration, whose limits
	// it keeps (CopiedLimits) until a version of it is written.
	CopyLimits bool
	CreatedAt  time.Time
	UpdatedAt  time.Time
	// Manageable: the caller may change it; set by the service.
	Manageable bool
	// PausedChannels is how many channels a workspace workflow paused in
	// alone (PauseIn); set by the service for the admins' overview.
	PausedChannels int
	// CommandTakenIn is how many channels with its label, of those the
	// admin reads, a workspace workflow's command is a channel's own
	// workflow's in, which runs there instead (Workspaces.TakenIn); set
	// for the admins' overview.
	CommandTakenIn int
	// CommandShadowed: another source took its command after it was
	// saved (an integration an admin registered then), which the menu
	// runs instead; set by the service for a channel's list and a read.
	CommandShadowed bool
	// Pauses are a workspace workflow's pauses in one channel alone: in
	// the admins' overview those in the channels the admin reads, in a
	// channel's list (Store.Labeled) the one there.
	Pauses []ChannelPause
}

// ChannelPause is a workspace workflow paused in one channel alone, for
// that channel's reason, until an admin resumes it there (ResumeIn) or
// enables the workflow.
type ChannelPause struct {
	ChannelID uuid.UUID
	Reason    string
	PausedAt  time.Time
}

// Stored is w as a store reads it: an enabled workflow is paused for no
// reason, though the release before, which knows none, enables one
// without clearing it.
func Stored(w Workflow) Workflow {
	if w.Enabled {
		w.PausedReason = ""
	}
	return w
}

// Workspace reports whether w is a workspace workflow.
func (w Workflow) Workspace() bool { return w.Scope == ScopeWorkspace }

// Personal reports whether w is a person's own workflow.
func (w Workflow) Personal() bool { return w.Scope == ScopePerson }

// InChannel is w as it runs in channelID: a workspace workflow's run
// belongs to one labeled channel, whose limits, payer, autonomy and
// topic hold for it ("the place"). A channel's workflow stays as it is.
func (w Workflow) InChannel(channelID uuid.UUID) Workflow {
	if w.Workspace() {
		w.ChannelID = channelID
	}
	return w
}

// Command is the slash command w's trigger registers, without the slash;
// "" when its trigger is no command or names none.
func (w Workflow) Command() string { return definition.CommandOf(w.Definition) }

// Acts reports whether w starts runs: enabled, and with an owner unless
// it is a workspace workflow, which has none.
func (w Workflow) Acts() bool {
	return w.Enabled && (w.Workspace() || w.OwnerID != (uuid.UUID{}))
}

// Version is one version of a workflow's definition. A workflow run
// finishes on the version it started with.
type Version struct {
	Number     int
	Definition []byte
	// CreatedBy is who wrote it; zero once they were erased.
	CreatedBy uuid.UUID
	CreatedAt time.Time
}

// Request creates a workflow, or is checked by Validate.
type Request struct {
	Scope Scope
	// ChannelID is a channel's workflow's channel, LabelID a workspace
	// workflow's label; each scope takes its own and not the other, and a
	// person's workflow neither.
	ChannelID  uuid.UUID
	LabelID    uuid.UUID
	Name       string
	Enabled    *bool
	Definition []byte
	// newChannel is a channel's workflow whose channel does not exist yet
	// (ValidateInNewChannel).
	newChannel bool
}

// Change changes a workflow that is still at Version; only the fields set
// change, and a new Definition is a new version.
type Change struct {
	Version    int
	Name       *string
	Enabled    *bool
	Definition []byte
	// Autonomy keeps the owner, as a rename does: the workflow writes no
	// more than before, only waits for a person or not (docs/explanation/workflows.md,
	// "Autonomy": its managers set it).
	Autonomy *identity.Autonomy
}

// Problem is one thing wrong with a request, at its JSON pointer
// (/definition/steps/2/text), with its code, the values it names and its
// English message: a definition's, the request's and the policy's
// problems have one list of codes.
type Problem = definition.Problem

// problem is the problem of code at path (definition.NewProblem).
func problem(path string, code definition.Code, params definition.Params) Problem {
	return definition.NewProblem(path, code, params)
}

// Code and Params are a problem's code and the values its text names.
type (
	Code   = definition.Code
	Params = definition.Params
)

// NewProblem is the problem of code at path, its message the code's
// English text with params put in; a code it does not know has none.
// The templates module reports the problems of a template's own fields
// in these codes (docs/explanation/templates.md).
func NewProblem(path string, code Code, params Params) Problem {
	return definition.NewProblem(path, code, params)
}

// References are the names between double braces in text that a run
// resolves: a template's rendering keeps them as its text has them
// (docs/explanation/templates.md).
func References(text string) []string { return definition.References(text) }

// The codes of a field's value that another module's check reports too.
const (
	CodeNeeded       = definition.CodeNeeded
	CodeUnknownField = definition.CodeUnknownField
	CodeText         = definition.CodeText
	CodePlainText    = definition.CodePlainText
	CodeNumber       = definition.CodeNumber
	CodeOneOf        = definition.CodeOneOf
	CodeTimeOfDay    = definition.CodeTimeOfDay
	CodeTimeZone     = definition.CodeTimeZone
	CodeList         = definition.CodeList
	CodeTooLarge     = definition.CodeTooLarge
	CodeScope        = definition.CodeScope
	// CodeExampleValue is an example where an id must go: a template's
	// value when it is applied (docs/explanation/templates.md).
	CodeExampleValue = definition.CodeExampleValue
)

// under is problems of a part of the request at their paths below its
// pointer, prefix.
func under(prefix string, problems []Problem) []Problem {
	out := make([]Problem, len(problems))
	for i, p := range problems {
		p.Path = prefix + p.Path
		out[i] = p
	}
	return out
}

// Payer is who pays an agent step: the channel side of the run's
// channel (docs/explanation/assistants.md#who-pays, ADR 0037 "Billing"): a channel's workflow's channel,
// or for a workspace workflow each channel with LabelID, the one a run
// belongs to.
type Payer struct {
	StepID    string
	Side      string
	ChannelID uuid.UUID
	LabelID   uuid.UUID
}

// The sides that pay an agent step: the channel side of the run's
// channel, or the personal side of a person's workflow's owner.
const (
	SideChannel  = "channel"
	SidePersonal = "personal"
)

// Validation is a checked request.
type Validation struct {
	Problems []Problem
	// Places are the channels the definition names, the workflow's own
	// first.
	Places []uuid.UUID
	Payers []Payer
	// Examples are the example values where an id goes; only Validate
	// takes them.
	Examples []Example
	// Allowed is what the workspace's policy allows whoever writes a
	// workflow, with the limits as they apply in its channel.
	Allowed Allowance
}

// Example is an example value where a place (Type place), a person or an
// assistant goes, at its path in the request.
type Example struct {
	Path  string
	Type  string
	Label string
}

// Kind is a trigger or step kind as JSON Schema of its fields and results.
type Kind struct {
	Kind    string
	Fields  map[string]any
	Results map[string]any
}

// PersonalData is what the module keeps of one person: the workflows they
// own and the versions they wrote, also of others' workflows.
type PersonalData struct {
	Workflows []Workflow
	Versions  []WrittenVersion
}

// WrittenVersion is a version a person wrote, without its definition,
// which is the channel's.
type WrittenVersion struct {
	WorkflowID uuid.UUID
	Number     int
	CreatedAt  time.Time
}

// AccountName is how a workflow's account is shown: as a workflow.
func AccountName(name string) string { return "Workflow: " + name }

// usableAccount refuses to enable a workflow whose account identity has
// disabled: that is an admin's decision, which a new account must not
// get around. An admin enables the account again, then the workflow.
func (s *Service) usableAccount(ctx context.Context, w Workflow) error {
	if w.AccountID == (uuid.UUID{}) {
		return nil
	}
	active, err := s.p.Accounts.ActiveOf(ctx, []uuid.UUID{w.AccountID})
	if err != nil || slices.Contains(active, w.AccountID) {
		return err
	}
	return fmt.Errorf("%w: the workflow's account is disabled; an admin enables it again", ErrConflict)
}

// ByUpgrade confirms the calls of a workspace workflow the upgrade copied
// from a registered command: they ran before it, so nothing waits for
// the admin who registered it, who may be gone. Any admin manages the
// workflow; a new version needs an admin's confirmation again.
var ByUpgrade = uuid.UUID{15: 1}

// Copy is a workflow the upgrade to 0.5.0 copies from an incoming or
// outgoing webhook, an event rule or a recurring task (docs/explanation/workflows.md,
// "Integrations, event rules and recurring tasks become workflows"):
// Workflow at version 1 with its source's id, written by its owner.
// Confirmed confirms its calls as the integration's creator set them up
// in a session; Place is the channel its account (the integration's) is
// a member of already, recorded so the account leaves it with the
// workflow.
type Copy struct {
	Workflow  Workflow
	Confirmed bool
	// By is who enabled a copy without an owner: the admin who registered
	// a command; zero for one with an owner, who did. Such a copy's calls
	// are confirmed by the upgrade (ByUpgrade), as they ran before it,
	// whether By is still an admin or not.
	By    uuid.UUID
	Place uuid.UUID
	// Notices go out with the copy, in its transaction: a recurring task's
	// person is told that its copy waits for them to check it.
	Notices []notify.Request
}

// CopyStore keeps the copies (Copy) as the Store. Each write of a copy's
// source runs in InCopy for its id, which comes first everywhere.
type CopyStore interface {
	// InCopy runs fn in a transaction holding id's copy lock (replicas).
	InCopy(ctx context.Context, id uuid.UUID, fn func(ctx context.Context) error) error
	// InsertCopy stores a copy at version 1, with no limit; false when a
	// workflow of its id is there or was deleted (CopyState.Deleted).
	// ErrNameTaken when its channel or person has a workflow of its name.
	InsertCopy(ctx context.Context, c Copy) (bool, error)
	// CopyOf is the copy of id as its source follows it.
	CopyOf(ctx context.Context, id uuid.UUID) (CopyState, error)
	// DropHeldCopy deletes, with ev, a held copy (Held) that never ran and
	// whose source went; false when it ran or a person touched it.
	DropHeldCopy(ctx context.Context, id uuid.UUID, ev Event) (bool, error)
	// EndCopy forgets a deleted copy once its source is deleted too.
	EndCopy(ctx context.Context, id uuid.UUID) error
	// CopyIDs are the copies, deleted ones not ended too, by id after after.
	CopyIDs(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error)
}

// CopyState is a copy as its source follows it: Workflow while it is
// there (Found), else Deleted from its deletion until EndCopy.
type CopyState struct {
	Workflow       Workflow
	Found, Deleted bool
}

// Held: only the copy wrote w, paused as it left it, no version written.
func Held(w Workflow) bool {
	return !w.Enabled && w.CopyLimits && (w.PausedReason == ErrorSourcePaused || w.PausedReason == ErrorOwnerLost || w.PausedReason == ErrorReview)
}
