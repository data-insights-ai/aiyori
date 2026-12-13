// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages/internal/postgres/gen"
)

// AllOf implements scheduledmessages.Store.
func (s *Store) AllOf(ctx context.Context, userID uuid.UUID) ([]scheduledmessages.Scheduled, error) {
	rows, err := s.q(ctx).AllScheduledOf(ctx, userID)
	return toScheduledList(rows), err
}

// ErasePerson implements scheduledmessages.Store: both tables at once.
func (s *Store) ErasePerson(ctx context.Context, userID uuid.UUID) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		if err := s.q(ctx).DeleteScheduledOf(ctx, userID); err != nil {
			return err
		}
		return s.q(ctx).DeleteProposalsOf(ctx, userID)
	})
}

// CountOf implements scheduledmessages.Store.
func (s *Store) CountOf(ctx context.Context, userID uuid.UUID, channels []uuid.UUID) (int, int, error) {
	row, err := s.q(ctx).CountScheduledOf(ctx, gen.CountScheduledOfParams{UserID: userID, Channels: channels})
	return int(row.Scheduled), int(row.Failed), err
}
