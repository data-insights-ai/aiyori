// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasets

import (
	"encoding/json/v2"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/notify/waiting"
)

// Changed is the realtime event of a data set created, changed, written,
// failed or deleted, on its channel's topic: it goes to every reader of the
// channel, so it carries the id alone, and each fetches what they may see.
const Changed = "data_set.changed"

// Event is a change for other screens.
type Event struct {
	ChannelID uuid.UUID
	// DataSetID is zero for a change of what waits for a person's yes
	// (waiting.EventChanged).
	DataSetID uuid.UUID
}

// Type is the event's name.
func (e Event) Type() string {
	if e.DataSetID == (uuid.UUID{}) {
		return waiting.EventChanged
	}
	return Changed
}

// Topic is the realtime channel the event goes to.
func (e Event) Topic() string { return chat.ChannelTopic(e.ChannelID) }

// Payload is the event as the browser receives it.
func (e Event) Payload() ([]byte, error) {
	out := map[string]string{"type": e.Type(), "channelId": e.ChannelID.String()}
	if e.DataSetID != (uuid.UUID{}) {
		out["dataSetId"] = e.DataSetID.String()
	}
	return json.Marshal(out, json.Deterministic(true))
}
