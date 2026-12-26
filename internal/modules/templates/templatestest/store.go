// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package templatestest holds the templates module's fakes: its store in
// memory, for tests and the module's wiretest.
package templatestest

import (
	"context"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
)

// Store keeps applied and written templates and the policy in memory and
// records their events.
type Store struct {
	mu      sync.Mutex
	applied []applying.Applied
	events  []templates.AppliedEvent
	written []templates.Written
	changes []templates.ChangedEvent
	policy  *templates.Policy
	// Fails, when set, is what the next Insert or Replace fails with.
	Fails error
}

var _ applying.Store = (*Store)(nil)

// Insert implements applying.Store.
func (s *Store) Insert(_ context.Context, a applying.Applied, ev templates.AppliedEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.Fails; err != nil {
		s.Fails = nil
		return err
	}
	a.Parts = slices.Clone(a.Parts) // stored is a copy, as in a row
	s.applied = append(s.applied, a)
	s.events = append(s.events, ev)
	return nil
}

// AddInvitations implements applying.Store.
func (s *Store) AddInvitations(_ context.Context, id uuid.UUID, issued map[uuid.UUID][]uuid.UUID, ev templates.AppliedEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.applied, func(a applying.Applied) bool { return a.ID == id })
	if i < 0 {
		return templates.ErrNotFound
	}
	s.applied[i].Parts = applying.WithInvitations(slices.Clone(s.applied[i].Parts), issued)
	s.events = append(s.events, ev)
	return nil
}

// Replace implements applying.Store.
func (s *Store) Replace(_ context.Context, was, next applying.Applied, ev templates.AppliedEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.Fails; err != nil {
		s.Fails = nil
		return err
	}
	i := slices.IndexFunc(s.applied, func(a applying.Applied) bool { return a.ID == was.ID })
	if i < 0 {
		return templates.ErrNotFound
	}
	if !applying.Unchanged(was, s.applied[i]) {
		return templates.ErrStale
	}
	s.applied[i].Version, s.applied[i].Values, s.applied[i].Parts = next.Version, next.Values, slices.Clone(next.Parts)
	s.applied[i].Claimed = next.Claimed
	s.events = append(s.events, ev)
	return nil
}

// Claim implements applying.Store.
func (s *Store) Claim(_ context.Context, was applying.Applied, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.applied, func(a applying.Applied) bool { return a.ID == was.ID })
	if i < 0 {
		return templates.ErrNotFound
	}
	if !applying.Unchanged(was, s.applied[i]) {
		return templates.ErrStale
	}
	s.applied[i].Claimed = at
	return nil
}

// Release implements applying.Store.
func (s *Store) Release(_ context.Context, id uuid.UUID, at time.Time, restored []applying.AppliedPart) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.applied, func(a applying.Applied) bool { return a.ID == id && a.Claimed.Equal(at) })
	if i >= 0 {
		s.applied[i].Claimed, s.applied[i].Parts = time.Time{}, applying.WithRestored(s.applied[i].Parts, restored)
	}
	return nil
}

// Delete implements applying.Store.
func (s *Store) Delete(_ context.Context, id uuid.UUID, claimed time.Time, ev templates.AppliedEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.applied, func(a applying.Applied) bool { return a.ID == id })
	if i < 0 {
		return templates.ErrNotFound
	}
	if !s.applied[i].Claimed.Equal(claimed) {
		return templates.ErrStale
	}
	s.applied = slices.Delete(s.applied, i, i+1)
	s.events = append(s.events, ev)
	return nil
}

// Applied implements applying.Store.
func (s *Store) Applied(_ context.Context, id uuid.UUID) (applying.Applied, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.applied, func(a applying.Applied) bool { return a.ID == id })
	if i < 0 {
		return applying.Applied{}, templates.ErrNotFound
	}
	return s.applied[i], nil
}

// Visible implements applying.Store.
func (s *Store) Visible(_ context.Context, viewer uuid.UUID, admin bool, before uuid.UUID, limit int) ([]applying.Applied, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []applying.Applied
	for _, a := range slices.Backward(s.applied) {
		seen := a.OwnerID == viewer || a.AppliedBy == viewer || admin && a.OwnerID == (uuid.UUID{})
		if seen && (before == (uuid.UUID{}) || a.ID.Compare(before) < 0) && len(out) < limit {
			out = append(out, a)
		}
	}
	return out, nil
}

// OwnedBy implements applying.Store.
func (s *Store) OwnedBy(_ context.Context, person uuid.UUID) ([]applying.Applied, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []applying.Applied
	for _, a := range s.applied {
		if a.OwnerID == person {
			out = append(out, a)
		}
	}
	return out, nil
}

// ErasePerson implements applying.Store.
func (s *Store) ErasePerson(_ context.Context, person uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.eraseAuthor(person)
	s.applied = slices.DeleteFunc(s.applied, func(a applying.Applied) bool { return a.OwnerID == person })
	for i := range s.applied {
		if s.applied[i].AppliedBy == person {
			s.applied[i].AppliedBy = uuid.UUID{}
		}
		s.applied[i].Values = applying.WithoutPerson(s.applied[i].Values, person)
	}
	return nil
}

// Events are the events of what was stored.
func (s *Store) Events() []templates.AppliedEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.events)
}

// Len is how many applied templates it holds.
func (s *Store) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.applied)
}
