// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memorytest

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// InsertKept implements memory.Store.
func (s *Store) InsertKept(_ context.Context, k memory.KeptEntry) error {
	defer s.lock()()
	k.Entry.ReminderID = uuid.UUID{} // no column keeps it
	s.data().kept = append(s.data().kept, k)
	return nil
}

// KeptEntries implements memory.Store.
func (s *Store) KeptEntries(_ context.Context, f memory.KeptFilter, after uuid.UUID, limit int) ([]memory.KeptEntry, error) {
	defer s.lock()()
	out := []memory.KeptEntry{}
	for _, k := range s.data().kept {
		if k.ID.Compare(after) > 0 && (f.Channel == (uuid.UUID{}) || f.Channel == k.Entry.ChannelID) &&
			(f.Person == (uuid.UUID{}) || slices.Contains(append(k.Entry.People(), k.By), f.Person)) {
			out = append(out, k)
		}
	}
	slices.SortFunc(out, func(a, b memory.KeptEntry) int { return a.ID.Compare(b.ID) })
	return out[:min(limit, len(out))], nil
}

// DeleteKept implements memory.Store.
func (s *Store) DeleteKept(_ context.Context, ids []uuid.UUID) error {
	defer s.lock()()
	s.data().kept = slices.DeleteFunc(s.data().kept, func(k memory.KeptEntry) bool { return slices.Contains(ids, k.ID) })
	return nil
}

// HeldChannels implements memory.Store.
func (s *Store) HeldChannels(_ context.Context, channels, people []uuid.UUID, from, to time.Time) ([]uuid.UUID, error) {
	defer s.lock()()
	all := s.sorted(func(memory.Entry) bool { return true })
	for _, k := range s.data().kept {
		all = append(all, k.Entry)
	}
	out := []uuid.UUID{}
	for _, e := range all {
		if !from.IsZero() && e.MessageAt.Before(from) || !to.IsZero() && !e.MessageAt.Before(to) {
			continue
		}
		by := []uuid.UUID{e.ProposedBy, e.RequestedBy, e.ConfirmedBy}
		if slices.Contains(channels, e.ChannelID) || slices.ContainsFunc(by, func(id uuid.UUID) bool { return slices.Contains(people, id) }) {
			out = append(out, e.ChannelID)
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return slices.Compact(out), nil
}
