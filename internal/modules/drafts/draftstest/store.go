// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package draftstest has an in-memory fake of the drafts module's Store
// and Harness, the module on the real chat service, for its tests and
// those of the modules that need it.
package draftstest

import (
	"context"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts"
)

type data struct {
	drafts map[uuid.UUID]drafts.Draft
	events []drafts.Event
}

func (d data) clone() data { return data{drafts: maps.Clone(d.drafts), events: slices.Clone(d.events)} }

// Store is an in-memory drafts.Store (moduletest.Memory): events count
// only when their transaction commits.
type Store struct{ m *moduletest.Memory[data] }

// NewStore returns an empty store.
func NewStore() *Store {
	return &Store{m: moduletest.NewMemory(data{drafts: map[uuid.UUID]drafts.Draft{}}, data.clone)}
}

func (s *Store) lock() func() { return s.m.Lock() }

func (s *Store) data() *data { return s.m.Data() }

// Events returns the committed events.
func (s *Store) Events() []drafts.Event {
	defer s.lock()()
	return slices.Clone(s.data().events)
}

// InTx implements drafts.Store.
func (s *Store) InTx(ctx context.Context, fn func(context.Context, drafts.Store) error) error {
	return s.m.Tx(func(m *moduletest.Memory[data]) error { return fn(ctx, &Store{m: m}) })
}

// Emit implements drafts.Store: in a transaction only.
func (s *Store) Emit(_ context.Context, e drafts.Event) error {
	if !s.m.InTx() {
		return moduletest.ErrOutsideTx
	}
	s.data().events = append(s.data().events, e)
	return nil
}

// SaveDraft implements drafts.Store.
func (s *Store) SaveDraft(_ context.Context, d drafts.Draft) (drafts.Draft, error) {
	defer s.lock()()
	for id, old := range s.data().drafts {
		if old.UserID == d.UserID && old.Place == d.Place {
			old.Markdown, old.UpdatedAt = d.Markdown, d.UpdatedAt
			s.data().drafts[id] = old
			return old, nil
		}
	}
	s.data().drafts[d.ID] = d
	return d, nil
}

// DeleteDraftAt implements drafts.Store.
func (s *Store) DeleteDraftAt(_ context.Context, userID uuid.UUID, place drafts.Place) error {
	defer s.lock()()
	maps.DeleteFunc(s.data().drafts, func(_ uuid.UUID, d drafts.Draft) bool { return d.UserID == userID && d.Place == place })
	return nil
}

// DeleteDraft implements drafts.Store.
func (s *Store) DeleteDraft(_ context.Context, userID, id uuid.UUID) (drafts.Draft, error) {
	defer s.lock()()
	d, ok := s.data().drafts[id]
	if !ok || d.UserID != userID {
		return drafts.Draft{}, drafts.ErrNotFound
	}
	delete(s.data().drafts, id)
	return d, nil
}

// DraftAt implements drafts.Store.
func (s *Store) DraftAt(_ context.Context, userID uuid.UUID, place drafts.Place) (drafts.Draft, error) {
	defer s.lock()()
	for _, d := range s.data().drafts {
		if d.UserID == userID && d.Place == place {
			return d, nil
		}
	}
	return drafts.Draft{}, drafts.ErrNotFound
}

// CountDrafts implements drafts.Store.
func (s *Store) CountDrafts(_ context.Context, userID uuid.UUID) (int, error) {
	defer s.lock()()
	return moduletest.Count(s.data().drafts, func(d drafts.Draft) bool { return d.UserID == userID }), nil
}

// DraftsOf implements drafts.Store.
func (s *Store) DraftsOf(_ context.Context, l module.Listing, textLength int) ([]drafts.Draft, error) {
	defer s.lock()()
	list := moduletest.Keyed(s.data().drafts, l, true, func(d drafts.Draft) (moduletest.Item, time.Time) {
		return moduletest.Item{ID: d.ID, User: d.UserID, Channel: d.ChannelID}, d.UpdatedAt
	})
	for i, d := range list {
		if r := []rune(d.Markdown); len(r) > textLength {
			list[i].Markdown = string(r[:textLength])
		}
	}
	return list, nil
}

// Summary implements drafts.Store.
func (s *Store) Summary(_ context.Context, userID uuid.UUID, channels []uuid.UUID) (drafts.Summary, error) {
	defer s.lock()()
	var out drafts.Summary
	drafted := map[uuid.UUID]bool{}
	for _, d := range s.data().drafts {
		if d.UserID == userID && (channels == nil || slices.Contains(channels, d.ChannelID)) {
			out.Drafts++
			drafted[d.ChannelID] = true
		}
	}
	out.Channels = slices.SortedFunc(maps.Keys(drafted), uuid.UUID.Compare)
	return out, nil
}

// AllOf implements drafts.Store.
func (s *Store) AllOf(_ context.Context, userID uuid.UUID) ([]drafts.Draft, error) {
	defer s.lock()()
	return moduletest.ListOf(s.data().drafts, userID, uuid.Nil(), nil, 1<<30, func(d drafts.Draft) moduletest.Item {
		return moduletest.Item{ID: d.ID, User: d.UserID, Channel: d.ChannelID}
	}), nil
}

// ErasePerson implements drafts.Store.
func (s *Store) ErasePerson(_ context.Context, userID uuid.UUID) error {
	defer s.lock()()
	maps.DeleteFunc(s.data().drafts, func(_ uuid.UUID, d drafts.Draft) bool { return d.UserID == userID })
	return nil
}

// DeleteDraftsBefore implements drafts.Store.
func (s *Store) DeleteDraftsBefore(_ context.Context, before time.Time, limit int) ([]drafts.Event, error) {
	defer s.lock()()
	var out []drafts.Event
	for id, d := range s.data().drafts {
		if len(out) < limit && d.UpdatedAt.Before(before) {
			out = append(out, drafts.Event{Type: drafts.DraftsChanged, UserID: d.UserID, ChannelID: d.ChannelID})
			delete(s.data().drafts, id)
		}
	}
	return out, nil
}
