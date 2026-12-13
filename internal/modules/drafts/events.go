// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package drafts

import (
	"context"
	"encoding/json/v2"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// EventType names a realtime event of the module.
type EventType string

// DraftsChanged tells the person's tabs that a draft of a channel was
// saved, cleared or deleted.
const DraftsChanged EventType = "drafts.changed"

// Event is a change the person's tabs refetch on, with identifiers only.
type Event struct {
	Type      EventType
	UserID    uuid.UUID
	ChannelID uuid.UUID
}

// Topic is the person's own realtime channel.
func (e Event) Topic() string { return chat.UserTopic(e.UserID) }

// Payload is the event's type and the draft's channel.
func (e Event) Payload() ([]byte, error) {
	return json.Marshal(map[string]string{"type": string(e.Type), "channelId": e.ChannelID.String()}, json.Deterministic(true))
}

// emitter collects a transaction's events and writes them in it.
type emitter struct {
	tx     Store
	events []Event
}

func (e *emitter) add(ev Event) { e.events = append(e.events, ev) }

func (e *emitter) flush(ctx context.Context) error {
	for _, ev := range e.events {
		if err := e.tx.Emit(ctx, ev); err != nil {
			return err
		}
	}
	return nil
}
