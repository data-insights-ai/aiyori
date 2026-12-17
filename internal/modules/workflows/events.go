// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"encoding/json/v2"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// EventChanged is the realtime event that a channel's workflows changed:
// one was created, changed, enabled, paused or deleted. It goes to the
// channel's topic, whose members see its workflows, with ids only; the
// web app refetches (web/src/features/workflows/realtime.ts).
const EventChanged = "workflow.changed"

// EventOverviewChanged is the realtime event that a workflow of the
// workspace changed, for the admins' overview (ListAll). It goes to every
// admin (identity.AdminsTopic) without ids: one outside a private
// channel learns neither that it has a workflow nor when it was made.
// The web app refetches the overview.
const EventOverviewChanged = "workflow_overview.changed"

// OverviewPayload is EventOverviewChanged as the browser receives it.
func OverviewPayload() ([]byte, error) {
	return json.Marshal(map[string]string{"type": EventOverviewChanged})
}

// Event is a change for other screens.
type Event struct {
	ChannelID  uuid.UUID
	WorkflowID uuid.UUID
	// Notices go out with the change, in its transaction (notices.go).
	Notices []notify.Request
}

// Topic is the channel's realtime topic.
func (e Event) Topic() string { return chat.ChannelTopic(e.ChannelID) }

// Payload is the event as the browser receives it:
// {"type":"workflow.changed","channelId":"…","workflowId":"…"}, without
// workflowId when the channel's own limits changed.
func (e Event) Payload() ([]byte, error) {
	out := map[string]string{"type": EventChanged, "channelId": e.ChannelID.String()}
	if e.WorkflowID != (uuid.UUID{}) {
		out["workflowId"] = e.WorkflowID.String()
	}
	return json.Marshal(out, json.Deterministic(true))
}

func eventOf(w Workflow) Event { return Event{ChannelID: w.ChannelID, WorkflowID: w.ID} }

// EventRunChanged is the realtime event that a workflow run started,
// moved on or ended. It goes to the topic of the run's channel with ids
// only; the web app refetches its runs (listWorkflowRuns, getWorkflowRun).
const EventRunChanged = "workflow_run.changed"

// RunEvent is a run's change for other screens.
type RunEvent struct {
	ChannelID  uuid.UUID
	WorkflowID uuid.UUID
	RunID      uuid.UUID
	// Notices go out with the change, in its transaction (notices.go).
	Notices []notify.Request
	// Acted is what a step's effect is audited as (workflow_step.acted), in
	// the move's transaction too: a job that runs again after a move that
	// failed acts once, and is audited once.
	Acted []audit.Entry
}

// Topic is the run's channel's realtime topic.
func (e RunEvent) Topic() string { return chat.ChannelTopic(e.ChannelID) }

// Payload is the event as the browser receives it.
func (e RunEvent) Payload() ([]byte, error) {
	return json.Marshal(map[string]string{
		"type": EventRunChanged, "channelId": e.ChannelID.String(), "workflowId": e.WorkflowID.String(), "runId": e.RunID.String(),
	}, json.Deterministic(true))
}

// RunEventOf is the event of r's change.
func RunEventOf(r Run) RunEvent {
	return RunEvent{ChannelID: r.ChannelID, WorkflowID: r.WorkflowID, RunID: r.ID}
}
