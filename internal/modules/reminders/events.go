// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reminders

import (
	"context"
	"encoding/json/v2"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// EventType names a realtime event of the module.
type EventType string

// The events, each to the person's own topic with identifiers only.
const (
	// RemindersChanged: a reminder was set, changed, done or dropped.
	RemindersChanged EventType = "reminders.changed"
	// ReminderDue: a reminder fell due.
	ReminderDue EventType = "reminder.due"
)

// Event is a change the person's tabs refetch on.
type Event struct {
	Type       EventType
	UserID     uuid.UUID
	ReminderID uuid.UUID
}

// Topic is the person's own realtime channel.
func (e Event) Topic() string { return chat.UserTopic(e.UserID) }

// Payload is the event's type and the reminder's id.
func (e Event) Payload() ([]byte, error) {
	return json.Marshal(map[string]string{"type": string(e.Type), "reminderId": e.ReminderID.String()}, json.Deterministic(true))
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

func reminderEvent(t EventType, r Reminder) Event {
	return Event{Type: t, UserID: r.UserID, ReminderID: r.ID}
}
