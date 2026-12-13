// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/postgres/gen"
)

// InsertNotice implements identity.Store.
func (s *Store) InsertNotice(ctx context.Context, n identity.Notice) error {
	return s.q(ctx).InsertAccountNotice(ctx, gen.InsertAccountNoticeParams{
		ID: n.ID, UserID: n.UserID, Kind: string(n.Kind), Name: n.Name, Previous: n.Previous, CreatedAt: n.CreatedAt,
	})
}

// ClaimNotices implements notices.Store.
func (s *Store) ClaimNotices(ctx context.Context, userID uuid.UUID) ([]identity.Notice, error) {
	rows, err := s.q(ctx).ClaimAccountNotices(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]identity.Notice, len(rows))
	for i, r := range rows {
		out[i] = identity.Notice{
			ID: r.ID, UserID: r.UserID, Kind: identity.NoticeKind(r.Kind), Name: r.Name, Previous: r.Previous,
			Attempts: int(r.Attempts), CreatedAt: r.CreatedAt,
		}
	}
	return out, nil
}

// CountNoticeAttempt implements notices.Store.
func (s *Store) CountNoticeAttempt(ctx context.Context, id uuid.UUID) (int, error) {
	n, err := s.q(ctx).CountAccountNoticeAttempt(ctx, id)
	return int(n), notFound(err)
}

// DeleteNotice implements notices.Store.
func (s *Store) DeleteNotice(ctx context.Context, id uuid.UUID) error {
	return s.q(ctx).DeleteAccountNotice(ctx, id)
}
