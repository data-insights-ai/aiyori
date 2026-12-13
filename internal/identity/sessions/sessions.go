// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package sessions

import (
	"context"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// SessionView is a session as its owner sees it in the device list.
type SessionView struct {
	ID         uuid.UUID
	UserAgent  string
	CreatedAt  time.Time
	LastSeenAt time.Time
	Current    bool
}

// Logout ends the caller's current session.
func (s *Service) Logout(ctx context.Context) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	if err := s.revoke(ctx, p.UserID, func(ctx context.Context, tx Store) error {
		return tx.RevokeSession(ctx, p.SessionID, p.UserID, s.kernel.Now())
	}); err != nil {
		return err
	}
	s.kernel.Record(ctx, p, audit.SessionSignedOut, identity.SessionTarget(p.SessionID), nil)
	s.kernel.SessionsEnded(ctx, p.UserID)
	return nil
}

// Sessions lists the caller's live sessions, marking the current one.
func (s *Service) Sessions(ctx context.Context) ([]SessionView, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	sessions, err := s.store.SessionsOfUser(ctx, p.UserID, s.kernel.Now())
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	views := make([]SessionView, len(sessions))
	for i, session := range sessions {
		views[i] = SessionView{
			ID: session.ID, UserAgent: session.UserAgent, CreatedAt: session.CreatedAt,
			LastSeenAt: session.LastSeenAt, Current: session.ID == p.SessionID,
		}
	}
	return views, nil
}

// RevokeSession ends one of the caller's sessions, for example on a lost
// device.
func (s *Service) RevokeSession(ctx context.Context, id uuid.UUID) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	if err := s.revoke(ctx, p.UserID, func(ctx context.Context, tx Store) error { return tx.RevokeSession(ctx, id, p.UserID, s.kernel.Now()) }); err != nil {
		return err
	}
	s.kernel.Record(ctx, p, audit.SessionRevoked, identity.SessionTarget(id), nil)
	s.kernel.SessionsEnded(ctx, p.UserID)
	return nil
}

// RevokeAllSessions ends every session of the caller, the current one too.
func (s *Service) RevokeAllSessions(ctx context.Context) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	if err := s.revoke(ctx, p.UserID, func(ctx context.Context, tx Store) error {
		return tx.RevokeSessionsOfUser(ctx, p.UserID, s.kernel.Now())
	}); err != nil {
		return err
	}
	s.kernel.Record(ctx, p, audit.SessionsRevoked, identity.UserTarget(p.UserID), nil)
	s.kernel.SessionsEnded(ctx, p.UserID)
	return nil
}

// revoke ends sessions of userID by end and writes SessionEnded with it.
func (s *Service) revoke(ctx context.Context, userID uuid.UUID, end func(ctx context.Context, tx Store) error) error {
	return identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if err := end(ctx, tx); err != nil {
			return err
		}
		return identity.EmitSessionsEnded(ctx, tx, userID)
	})
}
