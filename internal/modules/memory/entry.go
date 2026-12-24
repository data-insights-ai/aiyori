// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memory

import (
	"time"
	"uuid"
)

// Kind is what an entry records.
type Kind string

// The kinds of an entry.
const (
	KindDecision Kind = "decision"
	// KindQuestion is an open question; closing it says it was answered.
	KindQuestion Kind = "question"
	// KindActionItem is who does what by when; closing it says it is done.
	KindActionItem Kind = "actionItem"
)

// State is whether an entry counts yet.
type State string

// The states of an entry: proposed until a person confirms it.
const (
	StateProposed  State = "proposed"
	StateConfirmed State = "confirmed"
)

// Entry is one thing a channel remembers, linked to the message it comes
// from.
type Entry struct {
	ID        uuid.UUID
	ChannelID uuid.UUID
	Kind      Kind
	State     State
	Text      string
	// MessageID is the message it comes from, zero once that message was
	// deleted after a person confirmed the entry; MessageAt is when that
	// message was written, which the entry follows into retention.
	MessageID uuid.UUID
	MessageAt time.Time
	// OwnerID and DueAt are an action item's: who does it, by when; zero
	// on the other kinds, and on a proposal that left them open.
	OwnerID uuid.UUID
	DueAt   time.Time
	// ReminderID is the owner's reminder of an open, confirmed action item
	// (reminders module); zero otherwise.
	ReminderID uuid.UUID
	// ProposedBy is the assistant or person that proposed it; RequestedBy
	// the person an assistant proposed it for; ConfirmedBy the person who
	// confirmed it. Each is zero once its person's account was deleted.
	ProposedBy  uuid.UUID
	RequestedBy uuid.UUID
	ConfirmedBy uuid.UUID
	ConfirmedAt time.Time
	// ClosedAt is when a question was answered or an action item done;
	// zero while open. A decision is never closed.
	ClosedAt time.Time
	// ClosedBy is the assistant that closed it (Service.Close); zero when a
	// person did.
	ClosedBy  uuid.UUID
	CreatedAt time.Time
	UpdatedAt time.Time
	// By is what proposed it: a person, or an assistant or a workflow with
	// its run (ProposedBy is the account).
	By By
	// Acting says automation wrote it in a channel that acts, from no
	// foreign input: it counts while still proposed (InEffect).
	Acting bool
	// Foreign are the URLs and mentions that made automation's entry a
	// proposal, with where they came from (foreign.Find).
	Foreign []Foreign
	// Rejected marks what Propose returns for a workflow's proposal of a
	// fixed id that a person rejected before, or whose message was
	// deleted: it is not stored again (Rejection).
	Rejected bool
}

// Closed reports whether the entry is settled.
func (e Entry) Closed() bool { return !e.ClosedAt.IsZero() }

// InEffect reports whether the entry counts: a person confirmed it, or
// automation wrote it in a channel that acts, from no foreign input. Its
// State keeps its meaning (docs/explanation/documents-and-polls.md, "The record keeps its states").
func (e Entry) InEffect() bool { return e.State == StateConfirmed || e.Acting }

// Decision is what a person made of a workflow's proposal
// (Service.Decided): an entry step that waits goes on with it.
type Decision string

// The decisions: none yet, confirmed, or rejected, which removes the
// proposal (as its message's deletion does).
const (
	DecisionOpen     Decision = ""
	DecisionAccepted Decision = "accepted"
	DecisionRejected Decision = "rejected"
)

// Rejection is a workflow's proposal that a person rejected, or whose
// message was deleted, kept by its id after the entry went: its run that
// proposes it again (a job that runs again) gets it as rejected instead of
// a new entry (Propose), and reads it so (Decided). Removals nobody
// decided (retention, an erasure) keep none.
type Rejection struct {
	EntryID       uuid.UUID
	WorkflowRunID uuid.UUID
	ChannelID     uuid.UUID
	At            time.Time
}

// KeepRejections is how long a Rejection is kept: longer than a workflow
// run stays open (30 days, ADR 0037 "Timeouts"), after which no run
// proposes or waits on it any more.
const KeepRejections = 31 * 24 * time.Hour

// ByKind is what proposed an entry.
type ByKind string

// The proposers: a person, an assistant's run, a workflow's run, or a
// poll's voters (its decision as the poll closed; ProposedBy is the
// poll's sender).
const (
	ByPerson    ByKind = "person"
	ByAssistant ByKind = "assistant"
	ByWorkflow  ByKind = "workflow"
	ByPoll      ByKind = "poll"
)

// By is who proposed an entry: a person, an assistant or a workflow with
// its run (the answer, the workflow run), or a poll. Zero Kind: an entry
// from before it was kept, by a person or an assistant as ProposedBy says.
type By struct {
	Kind  ByKind
	RunID uuid.UUID
}

// NewEntry is one entry of a proposal. ID, when set, makes proposing it
// idempotent: a module that may propose the same entry twice (a retried
// job) fixes its id first, and the entry of that id is returned instead of
// a second one. Zero: a new id.
type NewEntry struct {
	ID        uuid.UUID
	Kind      Kind
	Text      string
	MessageID uuid.UUID
	OwnerID   uuid.UUID
	DueAt     time.Time
	// OwnerByPerson says a person chose OwnerID (a workflow's definition
	// names them); otherwise automation chose it, and the owner counts as
	// a mention its material must carry (foreign.Find).
	OwnerByPerson bool
}

// Proposal is entries proposed from a conversation of one channel.
type Proposal struct {
	ChannelID uuid.UUID
	// Assistant is the assistant that proposes while it reads as the
	// caller (a slash command); zero when the caller proposes.
	Assistant uuid.UUID
	// For is the person an assistant proposes for, who asked it; zero
	// when nobody did (an observer) or the caller proposes for themselves.
	For uuid.UUID
	// RunID is the answer whose run proposes, zero for none (a person, a
	// command): an answer held for the person who asked proposes nothing,
	// as the channel reads its proposals.
	RunID uuid.UUID
	// WorkflowRunID is the workflow run whose step proposes, as the
	// workflow's account; zero for none.
	WorkflowRunID uuid.UUID
	// Propose makes automation's entries proposals whatever the channel's
	// autonomy: a workflow that proposes (identity.Stricter).
	Propose bool
	// Material is what the run read and was given, which automation's
	// entries are checked against for foreign input (foreign.Find).
	Material []Material
	Entries  []NewEntry
}

// Closing closes entries of one channel from what an assistant's run read
// there: For is the person it works for.
type Closing struct {
	ChannelID uuid.UUID
	For       uuid.UUID
	Entries   []uuid.UUID
}

// Change is what an edit changes; nil keeps a field. Closed applies to a
// question or action item in effect only.
type Change struct {
	Text    *string
	OwnerID *uuid.UUID
	DueAt   *time.Time
	Closed  *bool
}

// Filter narrows a listing; zero values keep everything. Automation keeps
// the entries an assistant, a workflow or a poll wrote, MessageID those of one
// message; Newest lists newest first, the cursor leading to older ones.
type Filter struct {
	State      State
	Kind       Kind
	Automation bool
	MessageID  uuid.UUID
	Newest     bool
}

// Keeps reports whether e passes f, as the store filters.
func (f Filter) Keeps(e Entry) bool {
	return (f.State == "" || f.State == e.State) &&
		(f.Kind == "" || f.Kind == e.Kind) &&
		(!f.Automation || e.By.Kind == ByAssistant || e.By.Kind == ByWorkflow || e.By.Kind == ByPoll) &&
		(f.MessageID == (uuid.UUID{}) || f.MessageID == e.MessageID)
}

// Past reports whether id comes after the cursor in f's order; a zero
// cursor starts at the first.
func (f Filter) Past(id, cursor uuid.UUID) bool {
	if f.Newest {
		return cursor == (uuid.UUID{}) || id.Compare(cursor) < 0
	}
	return id.Compare(cursor) > 0
}
