// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identitytest

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// A connected tool reading for its owner (oauth.Store, identity.Store).

// InsertOwnerAccess implements oauth.Store.
func (s *Store) InsertOwnerAccess(_ context.Context, a identity.OwnerAccess) error {
	defer s.lock()()
	s.data.oauth.owner[a.ID] = a
	return nil
}

// OwnerAccessByID implements oauth.Store.
func (s *Store) OwnerAccessByID(_ context.Context, id uuid.UUID) (identity.OwnerAccess, error) {
	defer s.lock()()
	a, ok := s.data.oauth.owner[id]
	return found(a, ok)
}

// MoveOwnerAccess implements oauth.Store.
func (s *Store) MoveOwnerAccess(_ context.Context, a identity.OwnerAccess, from identity.OwnerAccessState, after time.Time) error {
	defer s.lock()()
	old, ok := s.data.oauth.owner[a.ID]
	if !ok || old.State != from || !old.CreatedAt.After(after) {
		return identity.ErrNotFound
	}
	old.State, old.Scopes, old.Channels, old.Reason, old.DecidedAt, old.Until = a.State, a.Scopes, a.Channels, a.Reason, a.DecidedAt, a.Until
	s.data.oauth.owner[a.ID] = old
	return nil
}

// OfferedOwnerAccess implements oauth.Store.
func (s *Store) OfferedOwnerAccess(_ context.Context, keyID, messageID uuid.UUID, after time.Time) (identity.OwnerAccess, error) {
	defer s.lock()()
	for _, a := range s.data.oauth.owner {
		if a.KeyID == keyID && a.MessageID != nil && *a.MessageID == messageID && a.State == identity.OwnerAccessOffered && a.CreatedAt.After(after) {
			return a, nil
		}
	}
	return identity.OwnerAccess{}, identity.ErrNotFound
}

// WaitingOwnerAccess implements oauth.Store.
func (s *Store) WaitingOwnerAccess(_ context.Context, keyID uuid.UUID, after time.Time) (int, error) {
	defer s.lock()()
	n := 0
	for _, a := range s.data.oauth.owner {
		if a.KeyID == keyID && a.State == identity.OwnerAccessWaiting && a.CreatedAt.After(after) {
			n++
		}
	}
	return n, nil
}

// WaitingOwnerAccessOf implements oauth.Store.
func (s *Store) WaitingOwnerAccessOf(_ context.Context, owner uuid.UUID, after time.Time) ([]identity.OwnerAccess, error) {
	defer s.lock()()
	return newestFirst(s.data.oauth.owner,
		func(a identity.OwnerAccess) bool {
			return a.OwnerID == owner && a.State == identity.OwnerAccessWaiting && a.CreatedAt.After(after)
		},
		func(a identity.OwnerAccess) time.Time { return a.CreatedAt }), nil
}

// endOwnerAccess ends what is offered, waiting or granted and matches, at
// at, and returns whose it was.
func (s *Store) endOwnerAccess(at time.Time, match func(identity.OwnerAccess) bool) []uuid.UUID {
	defer s.lock()()
	var owners []uuid.UUID
	for id, a := range s.data.oauth.owner {
		open := a.State == identity.OwnerAccessOffered || a.State == identity.OwnerAccessWaiting ||
			(a.State == identity.OwnerAccessGranted && a.Until != nil && a.Until.After(at))
		if open && match(a) {
			a.State, a.Until = identity.OwnerAccessEnded, &at
			s.data.oauth.owner[id] = a
			owners = append(owners, a.OwnerID)
		}
	}
	slices.SortFunc(owners, uuid.UUID.Compare)
	return slices.Compact(owners)
}

// EndOwnerAccessOfKey implements identity.Store.
func (s *Store) EndOwnerAccessOfKey(_ context.Context, keyID uuid.UUID, at time.Time) ([]uuid.UUID, error) {
	return s.endOwnerAccess(at, func(a identity.OwnerAccess) bool { return a.KeyID == keyID }), nil
}

// EndMentionAccess implements oauth.Store.
func (s *Store) EndMentionAccess(_ context.Context, keys []uuid.UUID, channelID, owner uuid.UUID, at time.Time) error {
	s.endOwnerAccess(at, func(a identity.OwnerAccess) bool {
		return slices.Contains(keys, a.KeyID) && a.Kind == identity.OwnerAccessMention && a.ChannelID != nil && *a.ChannelID == channelID &&
			a.OwnerID == owner
	})
	return nil
}

// EndAllOwnerAccess implements oauth.Store.
func (s *Store) EndAllOwnerAccess(_ context.Context, at time.Time) error {
	s.endOwnerAccess(at, func(identity.OwnerAccess) bool { return true })
	return nil
}

// DeleteOverOwnerAccess implements oauth.Store.
func (s *Store) DeleteOverOwnerAccess(_ context.Context, before time.Time) (int64, error) {
	defer s.lock()()
	var n int64
	for id, a := range s.data.oauth.owner {
		if overBy(a, before) {
			delete(s.data.oauth.owner, id)
			n++
		}
	}
	return n, nil
}

// overBy reports whether a lets no tool read since before.
func overBy(a identity.OwnerAccess, before time.Time) bool {
	switch a.State {
	case identity.OwnerAccessOffered, identity.OwnerAccessWaiting:
		return !a.CreatedAt.After(before)
	case identity.OwnerAccessRefused:
		return a.DecidedAt != nil && !a.DecidedAt.After(before)
	default:
		return a.Until != nil && !a.Until.After(before)
	}
}

// GrantedOwnerAccess implements identity.Store.
func (s *Store) GrantedOwnerAccess(_ context.Context, keyID, handle uuid.UUID, now time.Time) (identity.OwnerAccess, error) {
	defer s.lock()()
	var out *identity.OwnerAccess
	for _, a := range s.data.oauth.owner {
		mine := a.ID == handle || (a.MessageID != nil && *a.MessageID == handle)
		if a.KeyID == keyID && mine && a.State == identity.OwnerAccessGranted && a.Until != nil && a.Until.After(now) &&
			(out == nil || a.CreatedAt.After(out.CreatedAt)) {
			out = &a
		}
	}
	if out == nil {
		return identity.OwnerAccess{}, identity.ErrNotFound
	}
	return *out, nil
}

// StandingOwnerAccessOf implements identity.Store.
func (s *Store) StandingOwnerAccessOf(_ context.Context, keyIDs []uuid.UUID, now time.Time) (map[uuid.UUID]time.Time, error) {
	defer s.lock()()
	out := map[uuid.UUID]time.Time{}
	for _, a := range s.data.oauth.owner {
		if slices.Contains(keyIDs, a.KeyID) && a.Kind == identity.OwnerAccessAsked && a.State == identity.OwnerAccessGranted &&
			a.Until != nil && a.Until.After(now) && a.Until.After(out[a.KeyID]) {
			out[a.KeyID] = *a.Until
		}
	}
	return out, nil
}
