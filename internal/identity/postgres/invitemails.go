// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/maybe"
)

// LeaseInviteMail implements invitations.Store.
func (s *Store) LeaseInviteMail(ctx context.Context, now, until time.Time, tokenHash []byte) (identity.Invite, error) {
	i, err := s.q(ctx).LeaseInviteMail(ctx, gen.LeaseInviteMailParams{ExpiresAt: now, MailNextAt: &until, TokenHash: tokenHash})
	return toInvite(i), notFound(err)
}

// SettleInviteMail implements invitations.Store.
func (s *Store) SettleInviteMail(ctx context.Context, id uuid.UUID, tokenHash []byte, state identity.MailState, attempts int, next *time.Time) (bool, error) {
	n, err := s.q(ctx).SettleInviteMail(ctx, gen.SettleInviteMailParams{
		ID: id, TokenHash: tokenHash, MailState: maybe.Of(string(state)), MailAttempts: int32(min(attempts, 1<<30)), MailNextAt: next, //nolint:gosec // bounded
	})
	return n == 1, err
}

// ExpireInviteMails implements invitations.Store.
func (s *Store) ExpireInviteMails(ctx context.Context, now time.Time) ([]uuid.UUID, error) {
	return s.q(ctx).ExpireInviteMails(ctx, now)
}

// FailInviteMails implements invitations.Store.
func (s *Store) FailInviteMails(ctx context.Context) ([]uuid.UUID, error) {
	return s.q(ctx).FailInviteMails(ctx)
}

// LockInvite implements invitations.Store.
func (s *Store) LockInvite(ctx context.Context, id uuid.UUID) (identity.Invite, error) {
	i, err := s.q(ctx).LockInvite(ctx, id)
	return toInvite(i), notFound(err)
}

// SetInviteMail implements invitations.Store.
func (s *Store) SetInviteMail(ctx context.Context, id uuid.UUID, state identity.MailState, attempts int, tokenHash []byte) error {
	n, err := s.q(ctx).SetInviteMail(ctx, gen.SetInviteMailParams{
		ID: id, MailState: maybe.Of(string(state)), MailAttempts: int32(min(attempts, 1<<30)), TokenHash: tokenHash, //nolint:gosec // bounded
	})
	if err == nil && n == 0 {
		return identity.ErrNotFound
	}
	return err
}

// PendingInvites implements invitations.Store.
func (s *Store) PendingInvites(ctx context.Context, now time.Time, limit int) ([]identity.Invite, error) {
	rows, err := s.q(ctx).PendingInvites(ctx, gen.PendingInvitesParams{ExpiresAt: now, Limit: int32(min(limit, 1<<30))}) //nolint:gosec // bounded
	return invites(rows), err
}

func invites(rows []gen.IdentityInvite) []identity.Invite {
	out := make([]identity.Invite, len(rows))
	for i, r := range rows {
		out[i] = toInvite(r)
	}
	return out
}
