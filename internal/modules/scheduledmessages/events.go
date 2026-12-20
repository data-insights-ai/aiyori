// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scheduledmessages

import (
	"context"
	"encoding/json/v2"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/notify/waiting"
)

// EventType names a realtime event of the module.
type EventType string

// ScheduledChanged tells the person's tabs that a scheduled message was
// set, changed, sent, failed or canceled.
const ScheduledChanged EventType = "scheduled-messages.changed"

// ProposalChanged tells the owner's tabs that one of their service
// accounts proposed a message, or that a proposal was sent or discarded:
// notify's one event of what waits for a person (listProposals).
const ProposalChanged EventType = waiting.EventChanged

// Event is a change the person's tabs refetch on, with identifiers only.
type Event struct {
	Type               EventType
	UserID             uuid.UUID
	ChannelID          uuid.UUID
	ScheduledMessageID uuid.UUID
	MessageProposalID  uuid.UUID
}

// Topic is the person's own realtime channel.
func (e Event) Topic() string { return chat.UserTopic(e.UserID) }

// Payload is the event's type and its identifiers.
func (e Event) Payload() ([]byte, error) {
	out := map[string]string{"type": string(e.Type)}
	for key, id := range map[string]uuid.UUID{"channelId": e.ChannelID, "scheduledMessageId": e.ScheduledMessageID, "proposalId": e.MessageProposalID} {
		if id != (uuid.UUID{}) {
			out[key] = id.String()
		}
	}
	return json.Marshal(out, json.Deterministic(true))
}

// Emitter collects a transaction's events and writes them in it.
type Emitter struct {
	tx     Store
	events []Event
}

// Add adds an event to write when the transaction commits.
func (e *Emitter) Add(ev Event) { e.events = append(e.events, ev) }

func (e *Emitter) flush(ctx context.Context) error {
	for _, ev := range e.events {
		if err := e.tx.Emit(ctx, ev); err != nil {
			return err
		}
	}
	return nil
}
