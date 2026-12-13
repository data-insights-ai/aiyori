// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tasks

import (
	"context"
	"encoding/json/v2"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// TasksChanged is the realtime event that tells the tabs of a task's person, and of its assistant's
// owner, that one was set, changed or ended.
const TasksChanged = "assistant-tasks.changed"

// Event is a change of a task, to one person's own topic, with
// identifiers only.
type Event struct {
	UserID uuid.UUID
	TaskID uuid.UUID
}

// Type is the event's name.
func (e Event) Type() string { return TasksChanged }

// Topic is the person's own realtime channel.
func (e Event) Topic() string { return chat.UserTopic(e.UserID) }

// Payload is the event's type and the task's id.
func (e Event) Payload() ([]byte, error) {
	return json.Marshal(map[string]string{"type": TasksChanged, "assistantTaskId": e.TaskID.String()}, json.Deterministic(true))
}

// emitter collects a transaction's events and writes them in it.
type emitter struct {
	tx     Store
	events []Event
}

func (e *emitter) flush(ctx context.Context) error {
	for _, ev := range e.events {
		if err := e.tx.Emit(ctx, ev); err != nil {
			return err
		}
	}
	return nil
}

// taskEvents tells the task's person and the assistant's owner.
func taskEvents(events *emitter, t AssistantTask, owner uuid.UUID) {
	events.events = append(events.events, Event{UserID: t.UserID, TaskID: t.ID})
	if owner != (uuid.UUID{}) && owner != t.UserID {
		events.events = append(events.events, Event{UserID: owner, TaskID: t.ID})
	}
}
