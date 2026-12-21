// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"context"
	"encoding/json/v2"
	"slices"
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
	// PersonID is a person's workflow's person, whose own topic alone hears
	// of it; such a workflow has no ChannelID.
	PersonID uuid.UUID
	// Labeled are the channels a workspace workflow's label reaches, each
	// told of its change as its own; such a workflow has no ChannelID.
	Labeled []uuid.UUID
	// Notices go out with the change, in its transaction (notices.go).
	Notices []notify.Request
	// Enables: the change writes or enables the workflow's version, so the
	// Update's writer becomes its enabler (Store.EnablerOf), stored with it.
	Enables bool
	// Commands: the change may change the composers' slash commands (a
	// workflow with a command), so module.SlashCommandsChanged goes out
	// with it, to everyone, without ids.
	Commands bool
	// Review: the change is to a person's own workflow that waits for
	// them to check it (ErrorReview), so their Waiting for you list hears
	// of it (waiting.EventChanged, the workflow's id).
	Review bool
}

// Each is the event once per list that shows the change: the workflow's
// channel, each channel its label reaches, or a person's own list.
func (e Event) Each() []Event {
	var out []Event
	if e.PersonID != (uuid.UUID{}) {
		out = append(out, Event{PersonID: e.PersonID, WorkflowID: e.WorkflowID})
	}
	if e.ChannelID != (uuid.UUID{}) {
		out = append(out, Event{ChannelID: e.ChannelID, WorkflowID: e.WorkflowID})
	}
	for _, id := range e.Labeled {
		out = append(out, Event{ChannelID: id, WorkflowID: e.WorkflowID})
	}
	return out
}

// Topic is the channel's realtime topic, or the person's own.
func (e Event) Topic() string { return topicOf(e.ChannelID, e.PersonID) }

// topicOf is a channel's topic, or a person's when personID is set.
func topicOf(channelID, personID uuid.UUID) string {
	if personID != (uuid.UUID{}) {
		return chat.UserTopic(personID)
	}
	return chat.ChannelTopic(channelID)
}

// Payload is the event as the browser receives it:
// {"type":"workflow.changed","channelId":"…","workflowId":"…"}, without
// workflowId when the channel's own limits changed, and without channelId
// for a person's workflow.
func (e Event) Payload() ([]byte, error) {
	out := map[string]string{"type": EventChanged}
	if e.PersonID == (uuid.UUID{}) {
		out["channelId"] = e.ChannelID.String()
	}
	if e.WorkflowID != (uuid.UUID{}) {
		out["workflowId"] = e.WorkflowID.String()
	}
	return json.Marshal(out, json.Deterministic(true))
}

// eventOf is the event of a change from each of ws to its last, to the
// last one's channel; with a command among them, the menus' too.
func eventOf(ws ...Workflow) Event {
	w := ws[len(ws)-1]
	ev := Event{ChannelID: w.ChannelID, WorkflowID: w.ID, Commands: HasCommand(ws...)}
	if w.Personal() {
		ev.PersonID = w.OwnerID
		ev.Review = slices.ContainsFunc(ws, func(w Workflow) bool { return w.PausedReason == ErrorReview })
	}
	return ev
}

// HasCommand reports whether one of ws registers a slash command, whose
// change the composers' menus hear.
func HasCommand(ws ...Workflow) bool {
	for _, w := range ws {
		if w.Command() != "" {
			return true
		}
	}
	return false
}

// eventOf is the event of a change from each of ws to its last: to its
// channel, or to each channel a workspace workflow's label is on
// (Workspaces.EventOf).
func (s *Service) eventOf(ctx context.Context, ws ...Workflow) (Event, error) {
	w := ws[len(ws)-1]
	if !w.Workspace() || s.p.Workspaces == nil {
		return eventOf(ws...), nil
	}
	ev, err := s.p.Workspaces.EventOf(ctx, w)
	ev.Commands = HasCommand(ws...)
	return ev, err
}

// EventRunChanged is the realtime event that a workflow run started,
// moved on or ended. It goes to the topic of the run's channel with ids
// only; the web app refetches its runs (listWorkflowRuns, getWorkflowRun).
const EventRunChanged = "workflow_run.changed"

// RunEvent is a run's change for other screens.
type RunEvent struct {
	ChannelID  uuid.UUID
	WorkflowID uuid.UUID
	RunID      uuid.UUID
	// PersonID is a person's workflow's run's person (Run.PersonID), whose
	// own topic alone hears of it.
	PersonID uuid.UUID
	// Notices go out with the change, in its transaction (notices.go).
	Notices []notify.Request
	// Unconfirmed are versions whose calls now wait for their confirmer,
	// kept with the move (AskStore.UnconfirmedOf).
	Unconfirmed []Unconfirmed
	// Acted is what a step's effect is audited as (workflow_step.acted), in
	// the move's transaction too: a job that runs again after a move that
	// failed acts once, and is audited once.
	Acted []audit.Entry
}

// Topic is the run's channel's realtime topic, or its person's.
func (e RunEvent) Topic() string { return topicOf(e.ChannelID, e.PersonID) }

// Payload is the event as the browser receives it.
func (e RunEvent) Payload() ([]byte, error) {
	out := map[string]string{"type": EventRunChanged, "workflowId": e.WorkflowID.String(), "runId": e.RunID.String()}
	if e.PersonID == (uuid.UUID{}) {
		out["channelId"] = e.ChannelID.String()
	}
	return json.Marshal(out, json.Deterministic(true))
}

// RunEventOf is the event of r's change.
func RunEventOf(r Run) RunEvent {
	return RunEvent{ChannelID: r.ChannelID, WorkflowID: r.WorkflowID, RunID: r.ID, PersonID: r.PersonID}
}

// LabelsChanged is chat's news that a channel's labels changed: a label
// on or off it brings or takes a workspace workflow's command there, so
// the menus hear of it when one has a command (Store.LabelsChanged).
func (s *Service) LabelsChanged(ctx context.Context) error { return s.p.Store.LabelsChanged(ctx) }
