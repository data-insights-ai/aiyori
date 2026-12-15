// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"encoding/json/v2"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// EventChanged is the realtime event that a channel's workflows changed:
// one was created, changed, enabled, paused or deleted. It goes to the
// channel's topic, whose members see its workflows, with ids only; the
// web app refetches (web/src/features/workflows/realtime.ts).
const EventChanged = "workflow.changed"

// Event is a change for other screens.
type Event struct {
	ChannelID  uuid.UUID
	WorkflowID uuid.UUID
}

// Topic is the channel's realtime topic.
func (e Event) Topic() string { return chat.ChannelTopic(e.ChannelID) }

// Payload is the event as the browser receives it:
// {"type":"workflow.changed","channelId":"…","workflowId":"…"}.
func (e Event) Payload() ([]byte, error) {
	return json.Marshal(map[string]string{
		"type": EventChanged, "channelId": e.ChannelID.String(), "workflowId": e.WorkflowID.String(),
	}, json.Deterministic(true))
}

func eventOf(w Workflow) Event { return Event{ChannelID: w.ChannelID, WorkflowID: w.ID} }
