// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package record

import (
	"context"
	"iter"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// HoldReader is what one hold covers of chat; chat's records.Service is one.
type HoldReader interface {
	// HeldBy lists which of the messages hold covers.
	HeldBy(ctx context.Context, hold chat.Hold, messages []uuid.UUID) ([]uuid.UUID, error)
	// ScopeOf is the conversations and people hold names.
	ScopeOf(ctx context.Context, hold chat.Hold) (records.HeldScope, error)
}

// Held is the record's part of a legal hold's export (module.Held): the
// decisions, action items and questions the hold covers with what they
// were before every change and removal it kept.
type Held struct {
	s     *memory.Service
	chats HoldReader
}

// NewHeld builds it on the record of s.
func NewHeld(s *memory.Service, chats HoldReader) Held { return Held{s: s, chats: chats} }

// HeldEntry is one entry in a conversation's record.jsonl. By and RunID
// are what proposed it, Removed who took it out of the record.
type HeldEntry struct {
	ID         uuid.UUID     `json:"id"`
	Kind       memory.Kind   `json:"kind"`
	ProposedBy uuid.UUID     `json:"proposedBy,omitzero"`
	By         memory.ByKind `json:"by,omitempty"`
	RunID      uuid.UUID     `json:"runId,omitzero"`
	MessageID  uuid.UUID     `json:"messageId,omitzero"`
	MessageAt  time.Time     `json:"messageAt"`
	CreatedAt  time.Time     `json:"createdAt"`
	// Versions are what it was, oldest first; the last is what it is, or
	// was when it was removed.
	Versions []HeldVersion `json:"versions"`
	Removed  *HeldChange   `json:"removed,omitempty"`
}

// HeldVersion is one state of an entry.
type HeldVersion struct {
	State       memory.State `json:"state"`
	Text        string       `json:"text"`
	OwnerID     uuid.UUID    `json:"ownerId,omitzero"`
	DueAt       time.Time    `json:"dueAt,omitzero"`
	RequestedBy uuid.UUID    `json:"requestedBy,omitzero"`
	ConfirmedBy uuid.UUID    `json:"confirmedBy,omitzero"`
	ConfirmedAt time.Time    `json:"confirmedAt,omitzero"`
	ClosedAt    time.Time    `json:"closedAt,omitzero"`
	UpdatedAt   time.Time    `json:"updatedAt"`
	// Replaced is the change that ended this state.
	Replaced *HeldChange `json:"replaced,omitempty"`
}

// HeldChange is who changed or removed an entry, and when; without By it
// went with its message or an account.
type HeldChange struct {
	By uuid.UUID `json:"by,omitzero"`
	At time.Time `json:"at"`
}

// HeldFile implements module.Held.
func (Held) HeldFile() string { return "record.jsonl" }

// HeldConversations implements module.Held: those with an entry the hold
// covers by its people, or by its conversations; chat names those it
// covers a message in.
func (h Held) HeldConversations(ctx context.Context, hold chat.Hold) ([]uuid.UUID, error) {
	scope, err := h.chats.ScopeOf(ctx, hold)
	if err != nil {
		return nil, err
	}
	return h.s.Ports().Store.HeldChannels(ctx, scope.Channels, scope.Custodians, hold.From, hold.To)
}

// HeldItems implements module.Held: an entry of the conversation with all
// its states once the hold covers one of them. They are few, so they have
// no cursor.
func (h Held) HeldItems(ctx context.Context, hold chat.Hold, channelID uuid.UUID, _ string) iter.Seq2[module.HeldItem, error] {
	return func(yield func(module.HeldItem, error) bool) {
		items, err := h.items(ctx, hold, channelID)
		if err != nil {
			yield(module.HeldItem{}, err)
			return
		}
		for _, item := range items {
			if !yield(item, nil) {
				return
			}
		}
	}
}

func (h Held) items(ctx context.Context, hold chat.Hold, channelID uuid.UUID) ([]module.HeldItem, error) {
	states, err := h.states(ctx, channelID)
	if err != nil || len(states) == 0 {
		return nil, err
	}
	entries := make([]memory.Entry, len(states))
	for i, k := range states {
		entries[i] = k.Entry
	}
	c := memory.Coverage{From: hold.From, To: hold.To}
	if c.Scope, err = h.chats.ScopeOf(ctx, hold); err != nil {
		return nil, err
	}
	if c.Messages, err = h.chats.HeldBy(ctx, hold, memory.MessagesOf(entries)); err != nil {
		return nil, err
	}
	var out []module.HeldItem
	for len(states) > 0 {
		id := states[0].Entry.ID
		n := slices.IndexFunc(states, func(k memory.KeptEntry) bool { return k.Entry.ID != id })
		if n < 0 {
			n = len(states)
		}
		of := states[:n]
		states = states[n:]
		if slices.ContainsFunc(of, func(k memory.KeptEntry) bool { return c.Covers(k.Entry) }) {
			out = append(out, heldItem(of))
		}
	}
	return out, nil
}

// heldPageSize is how many rows states reads at once.
const heldPageSize = 500

// states are every state of the channel's entries, an entry's together and
// oldest first; what an entry is now has no time of a change. It reads the
// entries before what is kept of them, so one changed in between shows its
// former state twice rather than not at all.
func (h Held) states(ctx context.Context, channelID uuid.UUID) ([]memory.KeptEntry, error) {
	var live, kept []memory.KeptEntry
	for after := (uuid.UUID{}); ; {
		page, err := h.s.Ports().Store.EntriesOf(ctx, channelID, memory.Filter{}, after, heldPageSize)
		if err != nil {
			return nil, err
		}
		for _, e := range page {
			live = append(live, memory.KeptEntry{Entry: e})
		}
		if len(page) < heldPageSize {
			break
		}
		after = page[len(page)-1].ID
	}
	for after := (uuid.UUID{}); ; {
		page, err := h.s.Ports().Store.KeptEntries(ctx, memory.KeptFilter{Channel: channelID}, after, heldPageSize)
		if err != nil {
			return nil, err
		}
		kept = append(kept, page...)
		if len(page) < heldPageSize {
			break
		}
		after = page[len(page)-1].ID
	}
	// A row removed after the entries were read ends its entry.
	removed := map[uuid.UUID]bool{}
	for _, k := range kept {
		removed[k.Entry.ID] = removed[k.Entry.ID] || k.Removed
	}
	live = slices.DeleteFunc(live, func(k memory.KeptEntry) bool { return removed[k.Entry.ID] })
	all := slices.Concat(kept, live)
	slices.SortStableFunc(all, func(a, b memory.KeptEntry) int { return a.Entry.ID.Compare(b.Entry.ID) })
	return all, nil
}

// heldItem shows the states of one entry, oldest first.
func heldItem(of []memory.KeptEntry) module.HeldItem {
	first := of[0].Entry
	out := HeldEntry{
		ID: first.ID, Kind: first.Kind, ProposedBy: first.ProposedBy, By: first.By.Kind, RunID: first.By.RunID,
		MessageID: first.MessageID, MessageAt: first.MessageAt, CreatedAt: first.CreatedAt,
	}
	var people []uuid.UUID
	for _, k := range of {
		e := k.Entry
		v := HeldVersion{
			State: e.State, Text: e.Text, OwnerID: e.OwnerID, DueAt: e.DueAt, RequestedBy: e.RequestedBy,
			ConfirmedBy: e.ConfirmedBy, ConfirmedAt: e.ConfirmedAt, ClosedAt: e.ClosedAt, UpdatedAt: e.UpdatedAt,
		}
		switch {
		case k.Removed:
			out.Removed = &HeldChange{By: k.By, At: k.At}
		case !k.At.IsZero():
			v.Replaced = &HeldChange{By: k.By, At: k.At}
		}
		out.Versions = append(out.Versions, v)
		people = append(append(people, e.People()...), k.By)
	}
	return module.HeldItem{Value: out, People: people}
}
