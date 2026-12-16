// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identitytest

import (
	"context"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/records"
)

// The store implements the records' port.
var _ records.Store = (*Store)(nil)

// EraseUser implements identity.Store. The erased account leaves the
// users, as every lookup of the database skips it, and is remembered.
func (s *Store) EraseUser(_ context.Context, id uuid.UUID, at time.Time) ([]uuid.UUID, error) {
	defer s.lock()()
	u, ok := s.data.users[id]
	if !ok || u.Kind != identity.KindPerson {
		return nil, identity.ErrNotFound
	}
	s.dropDataOf(u)
	var released []uuid.UUID
	for k, a := range s.data.users {
		if a.OwnerID != nil && *a.OwnerID == id {
			// As in Postgres: an assistant becomes the organization's, a
			// person's own service account stays theirs.
			if a.Kind == identity.KindAssistant {
				a.OwnerID = nil
			}
			a.Disabled = true
			s.data.users[k] = a
			released = append(released, k)
		}
	}
	delete(s.data.users, id)
	if s.data.erased == nil {
		s.data.erased = map[uuid.UUID]time.Time{}
	}
	s.data.erased[id] = at
	return released, nil
}

// Erased implements identity.Store.
func (s *Store) Erased(_ context.Context, id uuid.UUID) (bool, error) {
	defer s.lock()()
	if _, ok := s.data.erased[id]; ok {
		return true, nil
	}
	if _, ok := s.data.users[id]; !ok {
		return false, identity.ErrNotFound
	}
	return false, nil
}

// ErasedIDs implements identity.Store.
func (s *Store) ErasedIDs(context.Context) ([]uuid.UUID, error) {
	defer s.lock()()
	return slices.SortedFunc(maps.Keys(s.data.erased), uuid.UUID.Compare), nil
}

// ErasedIDsAfter implements identity.Store.
func (s *Store) ErasedIDsAfter(_ context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	defer s.lock()()
	ids := slices.SortedFunc(maps.Keys(s.data.erased), uuid.UUID.Compare)
	ids = slices.DeleteFunc(ids, func(id uuid.UUID) bool { return id.Compare(after) <= 0 })
	return ids[:min(limit, len(ids))], nil
}

// dropDataOf removes what EraseUser deletes of u; the caller holds the lock.
func (s *Store) dropDataOf(u identity.User) {
	id := u.ID
	maps.DeleteFunc(s.data.invites, func(_ uuid.UUID, i identity.Invite) bool { return i.Email == u.Email })
	maps.DeleteFunc(s.data.passkeys, func(_ uuid.UUID, p identity.Passkey) bool { return p.UserID == id })
	s.data.emergency = slices.DeleteFunc(s.data.emergency, func(e uuid.UUID) bool { return e == id })
	delete(s.data.managed, id)
	maps.DeleteFunc(s.data.sessions, func(_ uuid.UUID, x identity.Session) bool { return x.UserID == id })
	maps.DeleteFunc(s.data.apiKeys, func(_ uuid.UUID, x identity.APIKey) bool { return x.UserID == id })
	delete(s.data.profiles, id)
	delete(s.data.prefs, id)
	maps.DeleteFunc(s.data.notices, func(_ uuid.UUID, n identity.Notice) bool { return n.UserID == id })
	maps.DeleteFunc(s.data.signOn.links, func(_ uuid.UUID, l identity.SignOnLink) bool { return l.UserID == id })
}
