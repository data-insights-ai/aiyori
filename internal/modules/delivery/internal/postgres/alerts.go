// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// threadOf is a thread's root for its column: NULL for a main view.
func threadOf(id uuid.UUID) *uuid.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	return &id
}

// ShowAlert implements delivery.AlertStore.
func (s *Store) ShowAlert(ctx context.Context, a delivery.Alert, at time.Time) error {
	return s.q(ctx).ShowAlert(ctx, gen.ShowAlertParams{
		ID: a.ID, UserID: a.UserID, ChannelID: a.ChannelID, ThreadRootID: threadOf(a.ThreadRootID), MessageID: a.MessageID, ShownAt: at,
	})
}

// HasAlert implements delivery.AlertStore.
func (s *Store) HasAlert(ctx context.Context, seen notify.Seen) (bool, error) {
	return s.q(ctx).HasAlert(ctx, gen.HasAlertParams{
		UserID: seen.UserID, ChannelID: seen.ChannelID, ThreadRootID: threadOf(seen.ThreadRootID), UpTo: seen.UpTo,
	})
}

// ReadAlert implements delivery.AlertStore.
func (s *Store) ReadAlert(ctx context.Context, seen notify.Seen, at time.Time) (bool, error) {
	rows, err := s.q(ctx).ReadAlert(ctx, gen.ReadAlertParams{
		UserID: seen.UserID, ChannelID: seen.ChannelID, ThreadRootID: threadOf(seen.ThreadRootID), UpTo: seen.UpTo, At: at,
	})
	return rows == 1, err
}

// AlertsRead implements delivery.AlertStore.
func (s *Store) AlertsRead(ctx context.Context, userID uuid.UUID, limit int) ([]uuid.UUID, error) {
	return s.q(ctx).AlertsRead(ctx, gen.AlertsReadParams{UserID: userID, MaxRows: safecast.IntToInt32(limit)})
}

// ForgetAlerts implements delivery.AlertStore.
func (s *Store) ForgetAlerts(ctx context.Context, userID uuid.UUID, ids []uuid.UUID) error {
	return s.q(ctx).ForgetAlerts(ctx, gen.ForgetAlertsParams{UserID: userID, Ids: ids})
}

// ClaimWithdrawal implements delivery.AlertStore.
func (s *Store) ClaimWithdrawal(ctx context.Context, subscriptionID uuid.UUID, at time.Time) (bool, error) {
	rows, err := s.q(ctx).ClaimWithdrawal(ctx, gen.ClaimWithdrawalParams{
		ID: subscriptionID, At: at, WindowStart: at.Add(-delivery.WithdrawalWindow), RenewedAfter: at.Add(-delivery.WithdrawalFresh),
		MaxCount: delivery.WithdrawalsPerWindow,
	})
	return rows == 1, err
}

// PruneAlerts implements delivery.AlertStore.
func (s *Store) PruneAlerts(ctx context.Context, before time.Time, limit int) (int, error) {
	rows, err := s.q(ctx).PruneAlerts(ctx, gen.PruneAlertsParams{Before: before, Batch: safecast.IntToInt32(limit)})
	return int(rows), err
}
