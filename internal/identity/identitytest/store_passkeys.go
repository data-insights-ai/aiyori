// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identitytest

import (
	"bytes"
	"cmp"
	"context"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/passkeys"
)

var _ passkeys.Store = (*Store)(nil)

// LockUser implements identity.Store; the fake has one writer at a time
// anyway, so it only checks the account exists.
func (s *Store) LockUser(_ context.Context, userID uuid.UUID) error {
	s.trace("LockUser")
	defer s.lock()()
	if _, ok := s.data.users[userID]; !ok {
		return identity.ErrNotFound
	}
	return nil
}

// EndPasskeySessions implements passkeys.Store.
func (s *Store) EndPasskeySessions(_ context.Context, passkeyID uuid.UUID, at time.Time) ([]identity.Session, error) {
	defer s.lock()()
	return s.endSessions(at, func(session identity.Session) bool { return session.Passkey != nil && *session.Passkey == passkeyID }), nil
}

// LockPasskey implements passkeys.Store.
func (s *Store) LockPasskey(_ context.Context, id, userID uuid.UUID) error {
	s.trace("LockPasskey")
	defer s.lock()()
	if p, ok := s.data.passkeys[id]; !ok || p.UserID != userID {
		return identity.ErrNotFound
	}
	return nil
}

// DeletePasskey implements passkeys.Store.
func (s *Store) DeletePasskey(_ context.Context, id, userID uuid.UUID) error {
	defer s.lock()()
	if p, ok := s.data.passkeys[id]; !ok || p.UserID != userID {
		return identity.ErrNotFound
	}
	delete(s.data.passkeys, id)
	for sid, session := range s.data.sessions {
		if session.Passkey != nil && *session.Passkey == id {
			session.Passkey = nil // ON DELETE SET NULL
			s.data.sessions[sid] = session
		}
	}
	return nil
}

// InsertPasskey implements identity.Store.
func (s *Store) InsertPasskey(_ context.Context, p identity.Passkey) error {
	defer s.lock()()
	s.data.passkeys[p.ID] = p
	return nil
}

// PasskeysOfUser implements identity.Store.
func (s *Store) PasskeysOfUser(_ context.Context, userID uuid.UUID) ([]identity.Passkey, error) {
	defer s.lock()()
	var out []identity.Passkey
	for p := range maps.Values(s.data.passkeys) {
		if p.UserID == userID {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b identity.Passkey) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), bytes.Compare(a.ID[:], b.ID[:]))
	})
	return out, nil
}

// UpdatePasskeyUse implements identity.Store.
func (s *Store) UpdatePasskeyUse(_ context.Context, credentialID, credential []byte, at time.Time) error {
	defer s.lock()()
	for id, p := range s.data.passkeys {
		if bytes.Equal(p.Credential.ID, credentialID) {
			p.Credential.Data, p.LastUsedAt = credential, &at
			s.data.passkeys[id] = p
			return nil
		}
	}
	return identity.ErrNotFound
}
