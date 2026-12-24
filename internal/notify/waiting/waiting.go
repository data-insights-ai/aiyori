// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package waiting is notify's part for what waits for a person's yes
// (listProposals, "Waiting for you" in Activity): the proposals every
// module keeps, read through the port Source each module implements, and
// the decision handed to the module that keeps the proposal.
package waiting

import (
	"context"
	"time"
	"uuid"
)

// Kind is what a proposal proposes; the module that keeps it names it.
type Kind string

// The kinds of 0.5.0; a later one (a workflow an agent proposes) comes
// with the module that keeps it.
const (
	// KindMessage is a message an agent proposes to post (scheduled
	// messages module).
	KindMessage Kind = "message"
	// KindSkill is a new skill or a change of one an assistant proposes
	// (assistant module).
	KindSkill Kind = "skill"
	// KindToolCall is an assistant's tool call, or its question, that waits
	// for the person who asked (assistant module).
	KindToolCall Kind = "toolCall"
	// KindRecordEntry is a proposed entry of a channel's record (memory
	// module).
	KindRecordEntry Kind = "recordEntry"
	// KindDocumentEdit is an edit automation suggests in a document
	// (documents module).
	KindDocumentEdit Kind = "documentEdit"
	// KindAsk is a workflow's question to named people, answered at its
	// message (workflows module).
	KindAsk Kind = "ask"
	// KindCallConfirm is a workflow's version whose calls wait for the
	// person who confirms them in a browser session (workflows module).
	KindCallConfirm Kind = "callConfirm"
	// KindWorkflowReview is a person's own workflow the upgrade copied
	// paused from a recurring task, which waits for them to check and
	// enable it (workflows module).
	KindWorkflowReview Kind = "workflowReview"
	// KindDataSetWrite is a workflow's first write into a data set (datasets
	// module).
	KindDataSetWrite Kind = "dataSetWrite"
)

// Proposal is one thing that waits for the caller's decision.
type Proposal struct {
	ID   uuid.UUID
	Kind Kind
	// ProposedBy is the account that proposed it: an agent's, a
	// workflow's or a person's.
	ProposedBy uuid.UUID
	// ChannelID, ThreadRootID and MessageID say where it is; zero where
	// none applies (a skill has no channel).
	ChannelID, ThreadRootID, MessageID uuid.UUID
	CreatedAt                          time.Time
	// ExpiresAt is when it stops waiting undecided; zero for never.
	ExpiresAt time.Time
	// Decidable is false for one decided where it waits (a workflow's
	// question, a workflow's calls), which Accept and Reject refuse with
	// DecidedWhere: "at its message", "with confirmWorkflow in a browser
	// session".
	Decidable    bool
	DecidedWhere string
	// Details is the kind's own description in the API's form, as the
	// keeping module's adapter writes it.
	Details any
}

// Key is a proposal's place in the list: oldest first, then by id.
type Key struct {
	At time.Time
	ID uuid.UUID
}

// KeyOf is p's place in the list.
func KeyOf(p Proposal) Key { return Key{At: p.CreatedAt, ID: p.ID} }

// Before reports whether k comes before o in the list.
func (k Key) Before(o Key) bool {
	if c := k.At.Compare(o.At); c != 0 {
		return c < 0
	}
	return k.ID.Compare(o.ID) < 0
}

// Listing asks a source for a page of the caller's proposals of one kind:
// in ChannelID when it is not zero, behind After when it is not nil, up
// to Limit, oldest first (Key).
type Listing struct {
	Kind      Kind
	ChannelID uuid.UUID
	After     *Key
	Limit     int
}

// Source is a module's proposals, which it keeps with its rules: who
// decides each and what a decision does. The caller is in the context;
// a source checks its own read and write scopes and a key's channels.
type Source interface {
	// Kinds are the kinds it keeps.
	Kinds() []Kind
	// Waiting lists the caller's proposals as l asks, sorted by Key; a
	// page shorter than l.Limit says none follow, so a source filters
	// before it cuts the page.
	Waiting(ctx context.Context, l Listing) ([]Proposal, error)
	// Proposal is one the caller decides, with everything to decide it;
	// false when the source keeps none of that id the caller decides.
	Proposal(ctx context.Context, id uuid.UUID) (Proposal, bool, error)
	// Accept decides p yes, with the kind's edits as JSON (nil for none),
	// and returns what it made in the API's form. Edits that break the
	// kind's rules are a *Refused, or the module's invalid input.
	Accept(ctx context.Context, p Proposal, edits []byte) (any, error)
	// Reject decides p no.
	Reject(ctx context.Context, p Proposal) error
	// Scopes are the module's own scopes its checks look for: an API key
	// with one of them reaches its kinds, and proposals:read and
	// proposals:write stand in for them (Service).
	Scopes() Scopes
}

// Scopes are what a source's kinds read with and decide with.
type Scopes struct {
	Read, Write []string
}

// Refused is an acceptance whose edits the keeping module refuses with a
// reason of its own and where (a skill's file that breaks the format).
type Refused struct {
	Reason, Where, Detail string
}

func (r *Refused) Error() string { return "waiting: refused: " + r.Detail }

// EventChanged is the realtime event that a proposal waits for someone
// now, or no longer: on the user:<id> of the person who decides it, or on
// channel:<id> for one everyone who posts there decides (an entry of a
// channel's record): the relay tells the members of a small conversation
// each on their own topic too. The module that keeps the proposal emits it in the
// transaction of the change; the client refetches listProposals.
const EventChanged = "proposals.changed"
