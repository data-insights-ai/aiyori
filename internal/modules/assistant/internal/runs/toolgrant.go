// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"time"
	"uuid"
)

// ToolGrant is what the api lets a run's module tools do: for whom, by
// which assistant where, and the API key it was asked with, zero for a
// browser session; the assistant's settings say which tools. Place,
// DraftContexts and MessageID record the ask. Only the api writes and
// reads it, so the work role cannot grant a run what nobody asked for.
type ToolGrant struct {
	RequestedBy uuid.UUID
	AssistantID uuid.UUID
	ChannelID   uuid.UUID
	// Place is where the run answers, which decides whether others read
	// what its tools read.
	Place GrantPlace
	// DraftContexts are what a draft revision was asked to read besides
	// the draft (assistant.DraftContext); none for any other run.
	DraftContexts []string
	// MessageID is the message that asked; zero for a draft and a wake.
	MessageID uuid.UUID
	KeyID     uuid.UUID
	// Woken is a follow-up's or a task's run, which no message asked:
	// the api granted it from the run that set it (or the person who did).
	Woken bool
	// WokenFrom is the run that set a woken run's task, zero for none or
	// unknown; PersonSet is a task the person set through the API, whose
	// row the api wrote. The work role writes the other tasks, so the audit
	// log names who asked a woken run only when PersonSet (ADR 0011).
	WokenFrom uuid.UUID
	PersonSet bool
	// ExpiresAt ends the grant: a run the work role sets writing again
	// later reads nothing with it.
	ExpiresAt time.Time
	// WorkflowID and RunDepth are the workflow's run whose step or message
	// it answers, zero for none, which a run it wakes keeps.
	WorkflowID uuid.UUID
	RunDepth   int
}

// GrantPlace is where a granted run answers.
type GrantPlace string

// The places of a grant.
const (
	// PlaceAnswers is a person's direct conversation with the assistant.
	PlaceAnswers GrantPlace = "answers"
	// PlaceMentions is a conversation others read: what the run's tools
	// read of the asker's own goes to the asker first.
	PlaceMentions GrantPlace = "mentions"
	// PlaceCommand is a command's private answer (a slash command, a
	// draft revision), which only its caller reads.
	PlaceCommand GrantPlace = "command"
	// PlaceUpkeep is a run that keeps a channel's record and document and
	// answers nowhere: it has the UpkeepTools alone.
	PlaceUpkeep GrantPlace = "upkeep"
)

// UpkeepTools are the modules' tools of an upkeep, which read and change
// what is in its channel.
var UpkeepTools = []string{"read_document", "edit_document"}

// Shared reports whether others read what the run answers, as anywhere
// that is not known to be private.
func (g ToolGrant) Shared() bool {
	return g.Place != PlaceAnswers && g.Place != PlaceCommand && g.Place != PlaceUpkeep
}

// Unattended reports whether nobody waits on the run: a wake, a command or
// an upkeep.
func (g ToolGrant) Unattended() bool {
	return g.Woken || g.Place == PlaceCommand || g.Place == PlaceUpkeep
}
