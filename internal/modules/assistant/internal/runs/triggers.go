// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

// Trigger is what started a run.
type Trigger string

// The triggers of a run.
const (
	// TriggerMention: the assistant was mentioned in a channel or thread.
	TriggerMention Trigger = "mention"
	// TriggerDirect: a person wrote in their direct conversation with the
	// assistant (docs/explanation/assistants.md#who-pays).
	TriggerDirect Trigger = "direct"
	// TriggerCommand: a person ran a slash command (docs/explanation/assistants.md#who-pays).
	TriggerCommand Trigger = "command"
	// TriggerObserve: the small model decided for the observer of a
	// channel whether to act on a new message (docs/explanation/assistants.md#who-pays).
	TriggerObserve Trigger = "observe"
	// TriggerObserveReply: the observer answers a message it chose to
	// answer, with the assistant's own model.
	TriggerObserveReply Trigger = "observeReply"
	// TriggerFollowUp: a follow-up the assistant set itself fell due; it
	// answers in its thread as if mentioned there.
	TriggerFollowUp Trigger = "followUp"
	// TriggerTask: a person's recurring task of their own assistant ran;
	// it answers in their direct conversation (docs/explanation/assistants.md#who-pays: personal).
	TriggerTask Trigger = "task"
	// TriggerEvaluation: the owner compares two versions of the assistant
	// on saved questions (internal/modules/assistant/internal/feedback); the owner pays.
	TriggerEvaluation Trigger = "evaluation"
	// TriggerEmbed: the work role embedded messages of a channel for the
	// workspace search, paid as a mention there by their author's side
	// (Workspace.Index); no assistant ran.
	TriggerEmbed Trigger = "embed"
	// TriggerSearch: a question to the workspace search was embedded,
	// paid as the run that asked (search_workspace) or by the person
	// who searched (searchWorkspace).
	TriggerSearch Trigger = "search"
	// TriggerMeeting: a meeting tool brought a transcript into a thread, and
	// the assistant of its feed summarizes it and proposes its entries;
	// the channel side pays, as for a mention by the person who connected
	// the feed (internal/modules/meetings).
	TriggerMeeting Trigger = "meeting"
	// TriggerEventRule: an event rule of the channel matched a message, a
	// file or a new member (internal/modules/assistant/internal/rules); no person
	// asked, the channel side pays, and the runs count per channel.
	TriggerEventRule Trigger = "eventRule"
	// TriggerWorkflow: a workflow's assistant step (ADR 0037) runs it for
	// the workflow's owner with the step's instruction; no person waits on
	// it, the channel side pays, and its runs share the event rules' runs
	// of the channel's hour.
	TriggerWorkflow Trigger = "workflow"
)
