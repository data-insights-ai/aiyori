// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module

import (
	"context"
	"time"
	"uuid"
)

// Copies is what the assistant module hands the workflows module on the
// upgrade to 0.5.0 (Provides.Copies, docs/adr/0037-workflows.md,
// "Integrations, event rules and recurring tasks become workflows"): its
// event rules and recurring tasks not copied yet, each by id after
// after. The workflows module stores a workflow of the same id and then
// marks the source copied, from when on only the workflow fires it. It
// checks no caller.
type Copies interface {
	UncopiedRules(ctx context.Context, after uuid.UUID, limit int) ([]CopiedRule, error)
	UncopiedTasks(ctx context.Context, after uuid.UUID, limit int) ([]CopiedTask, error)
	// MarkCopied marks a rule or a task copied; again, it changes nothing.
	MarkCopied(ctx context.Context, id uuid.UUID) error
}

// CopiedRule is a channel's event rule as the copy reads it: Kind is
// message, file, member, question or actionItem; CreatedBy is zero once
// its creator was erased.
type CopiedRule struct {
	ID, ChannelID, AssistantID, CreatedBy, SenderID uuid.UUID
	Name, Kind, Pattern, Instruction                string
	Words                                           []string
	AfterMinutes                                    int
	Paused                                          bool
}

// CopiedTask is a person's recurring task of their own assistant: it
// runs at RunAt's time of day in TimeZone, daily, on weekdays or weekly
// on RunAt's weekday.
type CopiedTask struct {
	ID, AssistantID, UserID uuid.UUID
	Instruction, Repeat     string
	TimeZone                string
	RunAt                   time.Time
}
