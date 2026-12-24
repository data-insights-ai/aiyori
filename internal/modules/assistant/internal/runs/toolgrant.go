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
	// WorkflowID and RunDepth are the workflow's run whose step it answers,
	// zero for none, which a run it wakes keeps.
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
)
