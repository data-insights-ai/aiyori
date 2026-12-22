// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identitytest

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/emergency"
)

var _ emergency.Store = (*Store)(nil)

// EmergencyAccounts implements identity.Store.
func (s *Store) EmergencyAccounts(context.Context) ([]uuid.UUID, error) {
	defer s.lock()()
	return slices.Clone(s.data.emergency), nil
}

// DeleteEmergencyAccount implements identity.Store.
func (s *Store) DeleteEmergencyAccount(_ context.Context, userID uuid.UUID) error {
	defer s.lock()()
	s.data.emergency = slices.DeleteFunc(s.data.emergency, func(id uuid.UUID) bool { return id == userID })
	return nil
}

// SetEmergencyAccounts implements emergency.Store.
func (s *Store) SetEmergencyAccounts(_ context.Context, ids []uuid.UUID, _ time.Time) error {
	defer s.lock()()
	s.data.emergency = slices.Clone(ids)
	return nil
}

// LockPasskeys implements identity.Store; the fake has one writer at a
// time anyway, so it only records the call.
func (s *Store) LockPasskeys(context.Context) error {
	s.trace("LockPasskeys")
	return nil
}

// LockPasskeysOf implements identity.Store, as LockPasskeys.
func (s *Store) LockPasskeysOf(context.Context, uuid.UUID) error {
	s.trace("LockPasskeysOf")
	return nil
}

// outside reports whether a passkey of userID is one "SSO only" ends:
// its owner is neither a guest nor an emergency account. The caller
// holds the lock.
func (s *Store) outside(userID uuid.UUID) bool {
	return s.data.users[userID].Role != identity.RoleGuest && !slices.Contains(s.data.emergency, userID)
}

// EndPasskeySessionsOutside implements identity.Store.
func (s *Store) EndPasskeySessionsOutside(_ context.Context, at time.Time) ([]identity.Session, error) {
	defer s.lock()()
	ended := s.outsideSessions(at)
	for _, session := range ended {
		session.Revoked = true
		s.data.sessions[session.ID] = session
		s.data.endedAt[session.ID] = at
	}
	return ended, nil
}

// outsideSessions are the live sessions at now of passkeys outside the
// emergency accounts. The caller holds the lock.
func (s *Store) outsideSessions(now time.Time) []identity.Session {
	var live []identity.Session
	for _, session := range s.data.sessions {
		if session.Revoked || session.Passkey == nil || !now.Before(session.ExpiresAt) {
			continue
		}
		if p, ok := s.data.passkeys[*session.Passkey]; ok && s.outside(p.UserID) {
			live = append(live, session)
		}
	}
	return live
}

// SSOOnlyEffect implements emergency.Store.
func (s *Store) SSOOnlyEffect(_ context.Context, now time.Time) (emergency.Effect, error) {
	defer s.lock()()
	e := emergency.Effect{Sessions: len(s.outsideSessions(now))}
	for _, p := range s.data.passkeys {
		if s.outside(p.UserID) {
			e.Passkeys++
		}
	}
	for _, i := range s.data.invites {
		if pending(i) && i.Role != identity.RoleGuest && i.CreatedBy != nil {
			e.Invitations++
		}
	}
	losing := map[uuid.UUID]bool{}
	for _, p := range s.data.passkeys {
		if s.outside(p.UserID) {
			losing[p.UserID] = true
		}
	}
	for id := range losing {
		u := s.data.users[id]
		if u.Kind == identity.KindPerson && u.Role == identity.RoleMember && !u.Disabled && !s.linked(id) {
			e.UnlinkedMembers++
		}
	}
	return e, nil
}

// DeletePasskeysOutside implements identity.Store.
func (s *Store) DeletePasskeysOutside(context.Context) ([]uuid.UUID, error) {
	defer s.lock()()
	var owners []uuid.UUID
	for id, p := range s.data.passkeys {
		if !s.outside(p.UserID) {
			continue
		}
		owners = append(owners, p.UserID)
		delete(s.data.passkeys, id)
		for sid, session := range s.data.sessions {
			if session.Passkey != nil && *session.Passkey == id {
				session.Passkey = nil // ON DELETE SET NULL
				s.data.sessions[sid] = session
			}
		}
	}
	return owners, nil
}

// RevokeInvitesUnderSSOOnly implements identity.Store.
func (s *Store) RevokeInvitesUnderSSOOnly(_ context.Context, at time.Time) (int, error) {
	n := 0
	s.revoke(at, func(i identity.Invite) bool {
		if i.Role == identity.RoleGuest || i.CreatedBy == nil {
			return false
		}
		n++
		return true
	})
	return n, nil
}

// linked reports whether the account has a sign-on link; the caller
// holds the lock.
func (s *Store) linked(id uuid.UUID) bool {
	for _, l := range s.data.signOn.links {
		if l.UserID == id {
			return true
		}
	}
	return false
}
