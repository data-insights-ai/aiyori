// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compliance

import (
	"encoding/json/v2"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// EventType names what changed, in the past tense.
type EventType string

// The events: the workspace's policy changed (on chat.PublicChannels, which
// everyone signed in follows), or a channel's own period (on its topic).
// The web app refetches the retention it shows (web/src/realtime/).
const (
	RetentionUpdated        EventType = "retention.updated"
	ChannelRetentionUpdated EventType = "channel.retention_updated"
)

// Event is a change other browsers should see; identifiers only.
type Event struct {
	Type      EventType
	Topic     string
	ChannelID uuid.UUID
}

// Payload is the event as the browser receives it:
// {"type":"channel.retention_updated","channelId":"…"}.
func (e Event) Payload() ([]byte, error) {
	return json.Marshal(struct {
		Type      EventType `json:"type"`
		ChannelID uuid.UUID `json:"channelId,omitzero"`
	}{e.Type, e.ChannelID})
}

func retentionUpdated() Event {
	return Event{Type: RetentionUpdated, Topic: chat.PublicChannels}
}

func channelRetentionUpdated(channelID uuid.UUID) Event {
	return Event{Type: ChannelRetentionUpdated, Topic: chat.ChannelTopic(channelID), ChannelID: channelID}
}
