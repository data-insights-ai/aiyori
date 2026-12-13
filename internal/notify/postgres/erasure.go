// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/postgres/gen"
)

// PruneChannel implements notify.Store.
func (s *Store) PruneChannel(ctx context.Context, channelID uuid.UUID, before time.Time, limit int) (int, error) {
	rows, err := s.q(ctx).PruneChannel(ctx, gen.PruneChannelParams{Channel: channelID, CreatedBefore: before, Batch: int64(limit)})
	return int(rows), err
}

// EraseRecipient implements notify.Store, in one transaction.
func (s *Store) EraseRecipient(ctx context.Context, userID uuid.UUID) error {
	return s.InTx(ctx, func(ctx context.Context, tx notify.Store) error {
		q := s.q(ctx)
		for _, del := range []func(context.Context, uuid.UUID) error{q.DeleteNotificationsOf, q.DeleteSettingsOf, q.DeleteChannelSettingsOf} {
			if err := del(ctx, userID); err != nil {
				return err
			}
		}
		return nil
	})
}
