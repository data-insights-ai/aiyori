// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memory

import (
	"context"
	"encoding/json/v2"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify/waiting"
)

// EventType names what changed, in the past tense.
type EventType string

// The events. The web app maps them to the queries it refetches
// (web/src/realtime/).
const (
	// EntriesChanged: an entry of a channel was proposed, confirmed,
	// changed or deleted; it goes to the channel's topic, whose readers
	// see its record, and modules hear it (module.Provides.Emits): the
	// workflows module's recordChanged trigger, by its Change.
	EntriesChanged EventType = "channel-entries.changed"
	// NotesChanged: one of a person's notes for an assistant changed; it
	// goes to the person alone.
	NotesChanged EventType = "assistant-notes.changed"
	// ProposalsChanged: what waits in a channel may have changed, beside
	// each EntriesChanged: notify's one event of what waits for a person
	// (listProposals), on the channel's topic, whose posters decide.
	ProposalsChanged EventType = waiting.EventChanged
)

// EntryDecided is the module event of a workflow's proposal not in
// effect that a person confirmed or rejected, or whose message was
// deleted, by anyone and however, which takes the proposal and counts as
// its rejection (TellDecided; module.Provides.Emits). It goes on
// identity.ServerTopic
// alone, which no browser follows: the workflows module hears it and
// wakes the entry step that waits on the proposal by its message. Screens
// learn of the change from channel-entries.changed beside it.
const EntryDecided = "channel-entry.decided"

// EntryChange is what happened to the entry of a channel-entries.changed, for
// the modules that hear it; empty when an entry went with its message, a
// person's erasure or retention, which nothing is told of.
type EntryChange string

// The changes an entry's event names.
const (
	// ChangeWritten: proposed or written in effect.
	ChangeWritten EntryChange = "written"
	// ChangeConfirmed: a person confirmed a proposal.
	ChangeConfirmed EntryChange = "confirmed"
	// ChangeDone: a question was answered, an action item done.
	ChangeDone EntryChange = "done"
	// ChangeChanged: its text, owner or due date changed, or it reopened.
	ChangeChanged EntryChange = "changed"
	// ChangeRemoved: a person removed or rejected it.
	ChangeRemoved EntryChange = "removed"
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
	// MessageID is the message of a decided proposal (EntryDecided).
	MessageID uuid.UUID
	// Change is what happened to EntryID (EntriesChanged).
	Change EntryChange
}

// Topic is the realtime channel the event goes to: the channel's for an
// entry, the person's for a note, the modules' alone for a decision.
func (e Event) Topic() string {
	switch e.Type {
	case NotesChanged:
		return chat.UserTopic(e.UserID)
	case EntryDecided:
		return identity.ServerTopic
	}
	return chat.ChannelTopic(e.ChannelID)
}

// Payload is the event as the browser receives it:
// {"type":"channel-entries.changed","channelId":"…","entryId":"…","change":"written"}.
func (e Event) Payload() ([]byte, error) {
	out := map[string]string{"type": string(e.Type)}
	for key, id := range map[string]uuid.UUID{
		"channelId": e.ChannelID, "entryId": e.EntryID, "assistantId": e.AssistantID, "noteId": e.NoteID, "messageId": e.MessageID,
	} {
		if id != (uuid.UUID{}) {
			out[key] = id.String()
		}
	}
	if e.Change != "" {
		out["change"] = string(e.Change)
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
	told := map[uuid.UUID]bool{}
	for _, ev := range e.events {
		if err := e.tx.Emit(ctx, ev); err != nil {
			return err
		}
		if ev.Type != EntriesChanged || told[ev.ChannelID] {
			continue
		}
		told[ev.ChannelID] = true
		if err := e.tx.Emit(ctx, Event{Type: ProposalsChanged, ChannelID: ev.ChannelID}); err != nil {
			return err
		}
	}
	return nil
}

// EntryEvent is the event that e's channel's entries changed by c; it
// carries only ids and the change, and the clients refetch.
func EntryEvent(e Entry, c EntryChange) Event {
	return Event{Type: EntriesChanged, ChannelID: e.ChannelID, EntryID: e.ID, Change: c}
}

// TellDecided writes EntryDecided in tx for a workflow's proposal before
// that a person confirmed or rejected, or whose message was deleted, and
// keeps a rejection (Rejection), so the run cannot propose it again. A
// poll's decision removed or rejected, in effect or not, keeps a
// rejection of no run, so poll.closed heard again does not bring it back;
// nothing waits on it. Any other entry waits for nobody.
func TellDecided(ctx context.Context, tx Store, events *Emitter, before Entry, rejected bool, at time.Time) error {
	if before.By.Kind == ByPoll {
		if !rejected {
			return nil
		}
		return tx.InsertRejection(ctx, Rejection{EntryID: before.ID, ChannelID: before.ChannelID, At: at})
	}
	if before.By.Kind != ByWorkflow || before.State != StateProposed || before.Acting {
		return nil
	}
	events.Add(Event{Type: EntryDecided, ChannelID: before.ChannelID, EntryID: before.ID, MessageID: before.MessageID})
	if !rejected {
		return nil
	}
	return tx.InsertRejection(ctx, Rejection{EntryID: before.ID, WorkflowRunID: before.By.RunID, ChannelID: before.ChannelID, At: at})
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
