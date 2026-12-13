// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memory

import (
	"context"
	"encoding/json/v2"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// EventType names what changed, in the past tense.
type EventType string

// The events. The web app maps them to the queries it refetches
// (web/src/realtime/).
const (
	// EntriesChanged: an entry of a channel was proposed, confirmed,
	// changed or deleted; it goes to the channel's topic, whose readers
	// see its record.
	EntriesChanged EventType = "channel-entries.changed"
	// NotesChanged: one of a person's notes for an assistant changed; it
	// goes to the person alone.
	NotesChanged EventType = "assistant-notes.changed"
)

// Event is a change for other screens. It carries identifiers only,
// never text; zero ids are left out of the message.
type Event struct {
	Type EventType
	// ChannelID is the channel of an entry; UserID the person of a note.
	ChannelID   uuid.UUID
	UserID      uuid.UUID
	EntryID     uuid.UUID
	AssistantID uuid.UUID
	NoteID      uuid.UUID
}

// Topic is the realtime channel the event goes to: the channel's for an
// entry, the person's for a note.
func (e Event) Topic() string {
	if e.Type == NotesChanged {
		return chat.UserTopic(e.UserID)
	}
	return chat.ChannelTopic(e.ChannelID)
}

// Payload is the event as the browser receives it:
// {"type":"channel-entries.changed","channelId":"…","entryId":"…"}.
func (e Event) Payload() ([]byte, error) {
	out := map[string]string{"type": string(e.Type)}
	for key, id := range map[string]uuid.UUID{
		"channelId": e.ChannelID, "entryId": e.EntryID, "assistantId": e.AssistantID, "noteId": e.NoteID,
	} {
		if id != (uuid.UUID{}) {
			out[key] = id.String()
		}
	}
	return json.Marshal(out, json.Deterministic(true))
}

// Emitter collects the events of one transaction.
type Emitter struct {
	tx     Store
	events []Event
}

// Add adds an event to write with the transaction.
func (e *Emitter) Add(ev Event) { e.events = append(e.events, ev) }

func (e *Emitter) flush(ctx context.Context) error {
	for _, ev := range e.events {
		if err := e.tx.Emit(ctx, ev); err != nil {
			return err
		}
	}
	return nil
}

// EntryEvent is the event that e's channel's entries changed; it carries
// only ids, and the clients refetch.
func EntryEvent(e Entry) Event {
	return Event{Type: EntriesChanged, ChannelID: e.ChannelID, EntryID: e.ID}
}

// tellChannels tells each channel of entries once that its entries
// changed, the channels in the order of their ids: a conversation's
// position is held until the transaction commits (ADR 0032), so two
// transactions that tell the same channels must take them in one order,
// or each waits for the other.
func tellChannels(events *Emitter, entries []Entry) {
	var channels []uuid.UUID
	for _, e := range entries {
		if !slices.Contains(channels, e.ChannelID) {
			channels = append(channels, e.ChannelID)
		}
	}
	slices.SortFunc(channels, func(a, b uuid.UUID) int { return a.Compare(b) })
	for _, id := range channels {
		events.Add(Event{Type: EntriesChanged, ChannelID: id})
	}
}
