// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identitytest

import (
	"context"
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
func (s *Store) EndPasskeySessions(_ context.Context, passkeyID uuid.UUID, _ time.Time) ([]identity.Session, error) {
	defer s.lock()()
	var ended []identity.Session
	for id, session := range s.data.sessions {
		if !session.Revoked && session.Passkey != nil && *session.Passkey == passkeyID {
			session.Revoked = true
			s.data.sessions[id] = session
			ended = append(ended, session)
		}
	}
	return ended, nil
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
