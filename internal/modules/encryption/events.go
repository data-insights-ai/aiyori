// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package encryption

import (
	"context"
	"encoding/json/v2"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// EventType names a realtime event of the module. Each carries
// identifiers only; the browser refetches.
type EventType string

// The module's realtime events.
const (
	// GroupCommitted: a channel's group moved to a new epoch; its members'
	// browsers fetch the commit (channel topic).
	GroupCommitted EventType = "encryption.committed"
	// DeviceWelcomed: a welcome waits for one of the person's devices
	// (user topic).
	DeviceWelcomed EventType = "encryption.welcomed"
	// DevicesChanged: a person added or removed a device; the members of
	// the channels where one of their devices is in the group add or
	// remove it (channel topics, and the person's own topic).
	DevicesChanged EventType = "encryption.devices_changed"
	// KeysChanged: a person set up their keys, regenerated their recovery
	// code or added a passkey (user topic).
	KeysChanged EventType = "encryption.keys_changed"
)

// Event is a change, to one channel's readers or to one person.
type Event struct {
	Type      EventType
	ChannelID uuid.UUID
	UserID    uuid.UUID
}

// Topic is the channel's topic when the event names one, else the
// person's.
func (e Event) Topic() string {
	if e.ChannelID != (uuid.UUID{}) {
		return chat.ChannelTopic(e.ChannelID)
	}
	return chat.UserTopic(e.UserID)
}

// Payload is the event's type and its identifiers.
func (e Event) Payload() ([]byte, error) {
	out := map[string]string{"type": string(e.Type)}
	if e.ChannelID != (uuid.UUID{}) {
		out["channelId"] = e.ChannelID.String()
	}
	if e.UserID != (uuid.UUID{}) {
		out["userId"] = e.UserID.String()
	}
	return json.Marshal(out, json.Deterministic(true))
}

// Emitter writes events in a transaction.
type Emitter interface {
	Emit(ctx context.Context, e Event) error
}
