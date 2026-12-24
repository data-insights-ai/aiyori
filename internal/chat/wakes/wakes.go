// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wakes says why an assistant answers without a message that
// asked it: the Wake an answer's job carries. It imports nothing of chat,
// as rich does, so chat's root can carry it.
package wakes

import "uuid"

// WakeKind says why an assistant answers without a message that asked
// it: the schedule module wakes it, an event rule of the channel starts
// it, or an integration wakes it.
type WakeKind string

// The kinds of a wake.
const (
	// WakeFollowUp: the assistant set itself a follow-up in a thread.
	WakeFollowUp WakeKind = "followUp"
	// WakeTask: a person's recurring task of their own assistant, answered
	// in their direct conversation with it.
	WakeTask WakeKind = "task"
	// WakeEventRule: an event rule of the channel matched a message, a file
	// or a new member (internal/modules/assistant/internal/rules).
	WakeEventRule WakeKind = "eventRule"
	// WakeAnswer: someone answered the buttons or form of the assistant's
	// answer (ItemID names it, AnsweredBy who); the run reads the answer.
	WakeAnswer WakeKind = "answer"
	// WakeMeeting: a meeting tool brought a transcript into the thread, and
	// the assistant of its feed summarizes it (internal/modules/meetings).
	WakeMeeting WakeKind = "meeting"
	// WakeWorkflow: a workflow's assistant step (ItemID names the workflow
	// run) with its instruction and the material it hands over.
	WakeWorkflow WakeKind = "workflow"
)

// Wake is what an answer that no message asked for does: the instruction
// the follow-up, the task, the event rule or the workflow's step stored,
// and, for a task or a person's workflow's agent step, the channel it
// reads as its owner (zero for none).
// ItemID names the schedule module's item, the event rule, the workflow
// run, or for a meeting the integrations module's import.
type Wake struct {
	Kind        WakeKind  `json:"kind"`
	ItemID      uuid.UUID `json:"itemId"`
	Instruction string    `json:"instruction"`
	ScopeID     uuid.UUID `json:"scopeId,omitzero"`
	// Depth is a follow-up's place in its chain (schedule.MaxFollowUpDepth),
	// zero for a task.
	Depth int `json:"depth,omitzero"`
	// Subject is what an event rule acted on that is no message: the person
	// who joined; zero otherwise.
	Subject uuid.UUID `json:"subject,omitzero"`
	// AgentDepth is the place in a chain of agents of the run that set the
	// follow-up or the task, which the woken run keeps
	// (assistant.MaxAgentDepth); zero for a run a person asked.
	AgentDepth int `json:"agentDepth,omitzero"`
	// AnsweredBy is who answered, for WakeAnswer.
	AnsweredBy uuid.UUID `json:"answeredBy,omitzero"`
	// Material is what a workflow's step hands its assistant besides the
	// instruction: the values its instruction names ({{trigger.x}}) that the
	// run holds, as data, never as instructions. Messages are the references
	// that name a message's text, by the message: the job carries no message's
	// text, and the run reads it as the workflow's owner when it starts.
	Material map[string]string    `json:"material,omitzero"`
	Messages map[string]uuid.UUID `json:"messages,omitzero"`
	// BilledChannelID is the channel whose side pays a workflow's step and
	// whose caps count it: the workflow's run's, wherever the step answers.
	BilledChannelID uuid.UUID `json:"billedChannelId,omitzero"`
	// Unowned is a workflow's step no person asked (a workspace
	// workflow's, which acts as its own account): it counts in no
	// person's runs of the hour, only in the paying channel's.
	Unowned bool `json:"unowned,omitzero"`
	// Personal is a person's own workflow's step (docs/explanation/workflows.md, "Billing"):
	// the personal side of its owner pays, within their own runs of the
	// hour, and no channel does (BilledChannelID is zero).
	Personal bool `json:"personal,omitzero"`
	// WorkflowID and RunDepth are the workflow of a step and how deep its run
	// is in a chain of runs, which what the answer writes names as its cause.
	WorkflowID uuid.UUID `json:"workflowId,omitzero"`
	RunDepth   int       `json:"runDepth,omitzero"`
	// ConfirmedBy is who set a follow-up's or a task's instruction as
	// their own, in the API or in a confirmation card; zero when an
	// assistant set it unconfirmed, so it is not their words.
	ConfirmedBy uuid.UUID `json:"confirmedBy,omitzero"`
}
