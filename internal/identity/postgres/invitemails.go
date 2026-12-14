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

// ClaimInviteMails implements invitations.Store.
func (s *Store) ClaimInviteMails(ctx context.Context) ([]identity.Invite, error) {
	rows, err := s.q(ctx).ClaimInviteMails(ctx)
	return invites(rows), err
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
