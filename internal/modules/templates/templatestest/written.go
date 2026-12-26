// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package templatestest

import (
	"cmp"
	"context"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
)

var _ templates.Store = (*Store)(nil)

// Audit drops what it is told: the audit of a test that checks none.
type Audit struct{}

// Record implements templates.Audit.
func (Audit) Record(context.Context, audit.Entry) {}

// InsertWritten implements templates.Store.
func (s *Store) InsertWritten(_ context.Context, w templates.Written, l templates.Limits, ev templates.ChangedEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.room(w, l, true) {
		return templates.ErrLimit
	}
	s.written = append(s.written, w)
	s.changes = append(s.changes, ev)
	return nil
}

// room reports whether w is within l.
func (s *Store) room(w templates.Written, l templates.Limits, isNew bool) bool {
	ofAuthor, ofWorkspace := 0, 0
	for _, o := range s.written {
		if o.AuthorID == w.AuthorID {
			ofAuthor++
		}
		if o.Scope == templates.ScopeWorkspace {
			ofWorkspace++
		}
	}
	return (!isNew || ofAuthor < l.PerPerson) && (w.Scope != templates.ScopeWorkspace || ofWorkspace < l.Workspace)
}

func (s *Store) writtenAt(id uuid.UUID) int {
	return slices.IndexFunc(s.written, func(w templates.Written) bool { return w.ID == id })
}

// UpdateWritten implements templates.Store.
func (s *Store) UpdateWritten(
	_ context.Context, w templates.Written, from int, published bool, l templates.Limits, ev templates.ChangedEvent,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if published && !s.room(w, l, false) {
		return templates.ErrLimit
	}
	i := s.writtenAt(w.ID)
	if i < 0 || s.written[i].Version != from {
		return templates.ErrVersion
	}
	s.written[i] = w
	s.changes = append(s.changes, ev)
	return nil
}

// DeleteWritten implements templates.Store.
func (s *Store) DeleteWritten(_ context.Context, id uuid.UUID, version int, ev templates.ChangedEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.writtenAt(id)
	if i < 0 || s.written[i].Version != version {
		return templates.ErrVersion
	}
	s.written = slices.Delete(s.written, i, i+1)
	s.changes = append(s.changes, ev)
	return nil
}

// Written implements templates.Store.
func (s *Store) Written(_ context.Context, id uuid.UUID) (templates.Written, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.writtenAt(id)
	if i < 0 {
		return templates.Written{}, templates.ErrNotFound
	}
	return s.written[i], nil
}

// VisibleWritten implements templates.Store.
func (s *Store) VisibleWritten(_ context.Context, viewer, before uuid.UUID, limit int) ([]templates.Written, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []templates.Written
	for _, w := range slices.SortedFunc(slices.Values(s.written), func(a, b templates.Written) int { return b.ID.Compare(a.ID) }) {
		seen := w.Scope == templates.ScopeWorkspace || w.AuthorID == viewer
		if seen && (before == (uuid.UUID{}) || w.ID.Compare(before) < 0) && len(out) < limit {
			w.Definition = nil
			out = append(out, w)
		}
	}
	return out, nil
}

// WrittenBy implements templates.Store.
func (s *Store) WrittenBy(_ context.Context, person uuid.UUID) ([]templates.Written, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []templates.Written
	for _, w := range s.written {
		if w.AuthorID == person {
			out = append(out, w)
		}
	}
	return out, nil
}

// eraseAuthor is ErasePerson's part of the written templates.
func (s *Store) eraseAuthor(person uuid.UUID) {
	s.written = slices.DeleteFunc(s.written, func(w templates.Written) bool {
		return w.AuthorID == person && w.Scope == templates.ScopePerson
	})
	for i := range s.written {
		if s.written[i].AuthorID == person {
			s.written[i].AuthorID = uuid.UUID{}
		}
	}
	if s.policy != nil && s.policy.UpdatedBy == person {
		s.policy.UpdatedBy = uuid.UUID{}
	}
}

// Policy implements templates.Store.
func (s *Store) Policy(context.Context) (templates.Policy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	def := templates.DefaultPolicy()
	return *cmp.Or(s.policy, &def), nil
}

// SetPolicy implements templates.Store.
func (s *Store) SetPolicy(ctx context.Context, p templates.Policy, from int, ev templates.ChangedEvent) error {
	now, _ := s.Policy(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	if now.Version != from {
		return templates.ErrVersion
	}
	p.Hidden = append([]string{}, p.Hidden...)
	s.policy = &p
	s.changes = append(s.changes, ev)
	return nil
}

// Changes are the events of the written templates and the policy.
func (s *Store) Changes() []templates.ChangedEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.changes)
}
