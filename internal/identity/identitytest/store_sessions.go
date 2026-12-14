// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identitytest

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/identity/sessions"
	"github.com/data-insights-ai/aiyori/internal/identity/settings"
	"github.com/data-insights-ai/aiyori/internal/maybe"
)

// The store implements the invitations' port.
var _ invitations.Store = (*Store)(nil)

// The store implements the sessions' port.
var _ sessions.Store = (*Store)(nil)

// The store implements the settings' port.
var _ settings.Store = (*Store)(nil)

// InsertInvite implements identity.Store, with the database's one
// pending invitation per address.
func (s *Store) InsertInvite(_ context.Context, i identity.Invite) error {
	defer s.lock()()
	for _, other := range s.data.invites {
		if strings.EqualFold(other.Email, i.Email) && pending(other) {
			return identity.ErrPendingInvite
		}
	}
	s.data.invites[i.ID] = i
	return nil
}

// InviteByTokenHash implements identity.Store.
func (s *Store) InviteByTokenHash(_ context.Context, hash []byte) (identity.Invite, error) {
	defer s.lock()()
	return first(s.data.invites, func(i identity.Invite) bool { return bytes.Equal(i.TokenHash, hash) })
}

// InviteByID implements identity.Store.
func (s *Store) InviteByID(_ context.Context, id uuid.UUID) (identity.Invite, error) {
	defer s.lock()()
	return found(s.data.invites[id], s.data.invites[id].ID == id)
}

func pending(i identity.Invite) bool { return i.AcceptedAt == nil && i.RevokedAt == nil }

// RevokePendingInvites implements identity.Store.
func (s *Store) RevokePendingInvites(_ context.Context, email string, at time.Time) error {
	s.revoke(at, func(i identity.Invite) bool { return i.Email == email })
	return nil
}

// RevokeExpiredInvites implements identity.Store.
func (s *Store) RevokeExpiredInvites(_ context.Context, email string, at time.Time) error {
	s.revoke(at, func(i identity.Invite) bool { return i.Email == email && !at.Before(i.ExpiresAt) })
	return nil
}

// RevokeInvitesIssuedBy implements identity.Store.
func (s *Store) RevokeInvitesIssuedBy(_ context.Context, userID uuid.UUID, at time.Time) error {
	s.revoke(at, func(i identity.Invite) bool { return i.CreatedBy != nil && *i.CreatedBy == userID })
	return nil
}

// revoke revokes the pending invitations that match.
func (s *Store) revoke(at time.Time, match func(identity.Invite) bool) {
	defer s.lock()()
	for id, i := range s.data.invites {
		if pending(i) && match(i) {
			i.RevokedAt = &at
			s.data.invites[id] = i
		}
	}
}

// AcceptInvite implements identity.Store.
func (s *Store) AcceptInvite(_ context.Context, id, userID uuid.UUID, at time.Time) error {
	defer s.lock()()
	i, ok := s.data.invites[id]
	if !ok || i.AcceptedAt != nil || i.RevokedAt != nil || !at.Before(i.ExpiresAt) {
		return identity.ErrInviteInvalid
	}
	i.AcceptedAt = &at
	s.data.invites[id] = i
	s.data.acceptedBy[id] = userID
	return nil
}

// InsertSession implements identity.Store.
func (s *Store) InsertSession(_ context.Context, session identity.Session) error {
	defer s.lock()()
	s.data.sessions[session.ID] = session
	return nil
}

// SessionByTokenHash implements identity.Store.
func (s *Store) SessionByTokenHash(_ context.Context, hash []byte) (identity.Session, error) {
	defer s.lock()()
	return first(s.data.sessions, func(session identity.Session) bool { return bytes.Equal(session.TokenHash, hash) })
}

// TouchSession implements identity.Store.
func (s *Store) TouchSession(_ context.Context, id uuid.UUID, at time.Time) error {
	defer s.lock()()
	session := s.data.sessions[id]
	session.LastSeenAt = at
	s.data.sessions[id] = session
	return nil
}

// SessionsOfUser implements identity.Store.
func (s *Store) SessionsOfUser(_ context.Context, userID uuid.UUID, now time.Time) ([]identity.Session, error) {
	defer s.lock()()
	return newestFirst(s.data.sessions,
		func(session identity.Session) bool {
			return session.UserID == userID && !session.Revoked && now.Before(session.ExpiresAt)
		},
		func(session identity.Session) time.Time { return session.LastSeenAt }), nil
}

// RevokeSession implements identity.Store.
func (s *Store) RevokeSession(_ context.Context, id, userID uuid.UUID, _ time.Time) error {
	defer s.lock()()
	session, ok := s.data.sessions[id]
	if !ok || session.UserID != userID || session.Revoked {
		return identity.ErrNotFound
	}
	session.Revoked = true
	s.data.sessions[id] = session
	return nil
}

// RevokeSessionsOfUser implements identity.Store.
func (s *Store) RevokeSessionsOfUser(_ context.Context, userID uuid.UUID, _ time.Time) error {
	defer s.lock()()
	for id, session := range s.data.sessions {
		if session.UserID == userID {
			session.Revoked = true
			s.data.sessions[id] = session
		}
	}
	return nil
}

// SessionByID implements identity.Store.
func (s *Store) SessionByID(_ context.Context, id uuid.UUID) (identity.Session, error) {
	defer s.lock()()
	return found(s.data.sessions[id], s.data.sessions[id].ID == id)
}

// Admission implements identity.Store.
func (s *Store) Admission(_ context.Context, userID uuid.UUID, keyID, sessionID *uuid.UUID) (identity.Admission, error) {
	defer s.lock()()
	u, ok := s.data.users[userID]
	if !ok {
		return identity.Admission{}, identity.ErrNotFound
	}
	a := identity.Admission{User: u}
	if g, ok := s.data.guests[userID]; ok {
		a.GuestEnds = &g.ExpiresAt
	}
	if k, ok := s.data.apiKeys[maybe.Value(keyID)]; ok && keyID != nil && k.UserID == userID {
		a.Key = &k
	}
	if session, ok := s.data.sessions[maybe.Value(sessionID)]; ok && sessionID != nil && session.UserID == userID {
		a.Session = &session
	}
	return a, nil
}

// ClaimInviteMails implements invitations.Store; the fake holds no locks.
func (s *Store) ClaimInviteMails(_ context.Context) ([]identity.Invite, error) {
	defer s.lock()()
	var out []identity.Invite
	for _, i := range s.data.invites {
		if pending(i) && i.MailState == identity.MailSending {
			out = append(out, i)
		}
	}
	slices.SortFunc(out, func(a, b identity.Invite) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out, nil
}

// SetInviteMail implements invitations.Store.
func (s *Store) SetInviteMail(_ context.Context, id uuid.UUID, state identity.MailState, attempts int, tokenHash []byte) error {
	defer s.lock()()
	i, ok := s.data.invites[id]
	if !ok {
		return identity.ErrNotFound
	}
	i.MailState, i.MailAttempts, i.TokenHash = state, attempts, tokenHash
	s.data.invites[id] = i
	return nil
}

// PendingInvites implements invitations.Store.
func (s *Store) PendingInvites(_ context.Context, now time.Time, limit int) ([]identity.Invite, error) {
	defer s.lock()()
	var out []identity.Invite
	for _, i := range s.data.invites {
		if pending(i) && now.Before(i.ExpiresAt) {
			out = append(out, i)
		}
	}
	slices.SortFunc(out, func(a, b identity.Invite) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out[:min(len(out), limit)], nil
}
