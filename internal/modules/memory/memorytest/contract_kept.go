// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memorytest

import (
	"reflect"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// keptStored: a former state comes back as it was, but for the reminder,
// by its channel or a person it names, after a cursor, until deleted.
func keptStored(t *testing.T, s memory.Store) {
	ctx := t.Context()
	ada, editor := uuid.NewV7(), uuid.NewV7()
	general, elsewhere := uuid.NewV7(), uuid.NewV7()
	full := actionItem(general, ada, day.Add(48*time.Hour))
	full.RequestedBy, full.ClosedAt = uuid.NewV7(), day.Add(time.Hour)
	full.By, full.Acting = memory.By{Kind: memory.ByWorkflow, RunID: uuid.NewV7()}, true
	full.Foreign = []memory.Foreign{{Value: "https://example.org", From: []memory.Origin{{Kind: "file"}}}}
	first := memory.KeptEntry{ID: uuid.NewV7(), Entry: full, At: day.Add(2 * time.Hour), By: editor}
	second := memory.KeptEntry{ID: uuid.NewV7(), Entry: newEntry(general, day), At: day.Add(3 * time.Hour), Removed: true}
	other := memory.KeptEntry{ID: uuid.NewV7(), Entry: newEntry(elsewhere, day), At: day}
	for _, k := range []memory.KeptEntry{second, other, first} {
		if err := s.InsertKept(ctx, k); err != nil {
			t.Fatal(err)
		}
	}
	list := func(f memory.KeptFilter, after uuid.UUID, limit int, want ...memory.KeptEntry) []memory.KeptEntry {
		t.Helper()
		got, err := s.KeptEntries(ctx, f, after, limit)
		if err != nil || !slices.EqualFunc(got, want, func(a, b memory.KeptEntry) bool { return a.ID == b.ID }) {
			t.Fatalf("%+v after %v: %+v, %v", f, after, got, err)
		}
		return got
	}
	got := list(memory.KeptFilter{Channel: general}, uuid.UUID{}, 10, first, second)
	full.ReminderID = uuid.UUID{}
	if !got[0].At.Equal(first.At) || got[0].By != editor || got[0].Removed || got[1].By != (uuid.UUID{}) || !got[1].Removed {
		t.Errorf("who and when: %+v", got)
	}
	if e := inUTC(got[0].Entry); !reflect.DeepEqual(e, full) {
		t.Errorf("the state %+v, want %+v", e, full)
	}
	list(memory.KeptFilter{Channel: general}, first.ID, 10, second)
	list(memory.KeptFilter{}, uuid.UUID{}, 2, first, second)
	list(memory.KeptFilter{Person: ada}, uuid.UUID{}, 10, first)
	list(memory.KeptFilter{Person: full.RequestedBy}, uuid.UUID{}, 10, first)
	list(memory.KeptFilter{Person: editor}, uuid.UUID{}, 10, first)
	if err := s.DeleteKept(ctx, []uuid.UUID{first.ID, uuid.NewV7()}); err != nil {
		t.Fatal(err)
	}
	list(memory.KeptFilter{}, uuid.UUID{}, 10, second, other)
}

// inUTC is e with its times in UTC, as the contract writes them.
func inUTC(e memory.Entry) memory.Entry {
	for _, at := range []*time.Time{&e.MessageAt, &e.DueAt, &e.ConfirmedAt, &e.ClosedAt, &e.CreatedAt, &e.UpdatedAt} {
		*at = at.UTC()
	}
	return e
}

// heldChannels: the channels with an entry, or a kept one, that is there or
// by one of the people, of a message within the bounds.
func heldChannels(t *testing.T, s memory.Store) {
	ada := uuid.NewV7()
	named, proposed, asked, kept, others := newEntry(uuid.NewV7(), day), newEntry(uuid.NewV7(), day), confirmed(newEntry(uuid.NewV7(), day)),
		newEntry(uuid.NewV7(), day), newEntry(uuid.NewV7(), day)
	proposed.ProposedBy, asked.ConfirmedBy, kept.RequestedBy = ada, ada, ada
	insert(t, s, named, proposed, asked, others)
	if err := s.InsertKept(t.Context(), memory.KeptEntry{ID: uuid.NewV7(), Entry: kept, At: day, Removed: true}); err != nil {
		t.Fatal(err)
	}
	all := slices.SortedFunc(slices.Values([]uuid.UUID{named.ChannelID, proposed.ChannelID, asked.ChannelID, kept.ChannelID}), uuid.UUID.Compare)
	for name, c := range map[string]struct {
		channels, people []uuid.UUID
		from, to         time.Time
		want             []uuid.UUID
	}{
		"unbounded":      {[]uuid.UUID{named.ChannelID}, []uuid.UUID{ada}, time.Time{}, time.Time{}, all},
		"within":         {[]uuid.UUID{named.ChannelID}, []uuid.UUID{ada}, day, day.Add(time.Second), all},
		"before the end": {[]uuid.UUID{named.ChannelID}, []uuid.UUID{ada}, time.Time{}, day, []uuid.UUID{}},
		"after it":       {[]uuid.UUID{named.ChannelID}, []uuid.UUID{ada}, day.Add(time.Second), time.Time{}, []uuid.UUID{}},
		"nothing named":  {nil, nil, time.Time{}, time.Time{}, []uuid.UUID{}},
	} {
		got, err := s.HeldChannels(t.Context(), c.channels, c.people, c.from, c.to)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, %v; want %v", name, got, err, c.want)
		}
	}
}
