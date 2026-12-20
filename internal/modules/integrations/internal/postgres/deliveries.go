// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"cmp"
	"context"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/postgres/gen"

	"github.com/data-insights-ai/aiyori/internal/egress"

	"github.com/bds421/rho-kit/core/v2/safecast"
	"github.com/bds421/rho-kit/runtime/v2/batchworker"
)

func toDelivery(r gen.IntegrationsDelivery) integrations.Delivery {
	return integrations.Delivery{
		ID: r.ID, IntegrationID: r.IntegrationID, ChannelID: maybe.Value(r.ChannelID),
		MessageID: cmp.Or(maybe.Value(r.MessageID), maybe.Value(r.AnswerMessageID)), AnsweredBy: maybe.Value(r.AnsweredBy), InvocationID: maybe.Value(r.InvocationID),
		Status: egress.DeliveryStatus(r.Status), Attempts: int(r.Attempts), StatusCode: int(r.StatusCode.Int32),
		Error: maybe.Value(r.Error), NextAttemptAt: r.NextAttemptAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		Body: r.Body, Answer: r.Answer,
	}
}

func toDeliveries(rows []gen.IntegrationsDelivery, err error) ([]integrations.Delivery, error) {
	if err != nil {
		return nil, err
	}
	out := make([]integrations.Delivery, len(rows))
	for i, r := range rows {
		out[i] = toDelivery(r)
	}
	return out, nil
}

func statusCode(code int) pgtype.Int4 {
	return pgtype.Int4{Int32: safecast.IntToInt32(min(max(code, 0), 999)), Valid: code != 0}
}

// InsertDelivery implements integrations.Store.
func (s *Store) InsertDelivery(ctx context.Context, d integrations.Delivery) (bool, error) {
	if d.AnsweredBy != (uuid.UUID{}) {
		n, err := s.q(ctx).InsertAnswerDelivery(ctx, gen.InsertAnswerDeliveryParams{
			ID: d.ID, IntegrationID: d.IntegrationID, ChannelID: ptr(d.ChannelID), AnswerMessageID: ptr(d.MessageID),
			AnsweredBy: ptr(d.AnsweredBy), NextAttemptAt: d.NextAttemptAt,
		})
		return n == 1, mapErr(err)
	}
	n, err := s.q(ctx).InsertDelivery(ctx, gen.InsertDeliveryParams{
		ID: d.ID, IntegrationID: d.IntegrationID, ChannelID: ptr(d.ChannelID), MessageID: ptr(d.MessageID),
		Status: string(d.Status), Attempts: safecast.IntToInt32(min(d.Attempts, 1<<20)), StatusCode: statusCode(d.StatusCode),
		Error: ptr(d.Error), NextAttemptAt: d.NextAttemptAt, CreatedAt: d.CreatedAt, InvocationID: ptr(d.InvocationID),
	})
	return n == 1, mapErr(err)
}

// ClaimDue implements integrations.Store.
func (s *Store) ClaimDue(ctx context.Context, now, leaseUntil time.Time, limit int, busy []uuid.UUID) ([]integrations.Delivery, error) {
	if busy == nil {
		busy = []uuid.UUID{} // sent as an empty array, never NULL
	}
	return toDeliveries(s.q(ctx).ClaimDueDeliveries(ctx, gen.ClaimDueDeliveriesParams{
		LeaseUntil: &leaseUntil, Now: &now, MaxRows: safecast.IntToInt32(min(limit, 1000)), Busy: busy,
	}))
}

// PendingDeliveries implements integrations.Store.
func (s *Store) PendingDeliveries(ctx context.Context, integrationID uuid.UUID) (int, error) {
	n, err := s.q(ctx).PendingDeliveries(ctx, integrationID)
	return int(n), err
}

// FinishDelivery implements integrations.Store; a delivery whose
// integration was deleted meanwhile is gone, which is no error.
func (s *Store) FinishDelivery(ctx context.Context, d integrations.Delivery, lease time.Time) error {
	n, err := s.q(ctx).FinishDelivery(ctx, gen.FinishDeliveryParams{
		ID: d.ID, Status: string(d.Status), Attempts: safecast.IntToInt32(min(d.Attempts, 1<<20)), StatusCode: statusCode(d.StatusCode),
		Error: ptr(d.Error), NextAttemptAt: d.NextAttemptAt, UpdatedAt: d.UpdatedAt, Lease: &lease, Answer: d.Answer,
	})
	return leased(ctx, n, err, d.ID, s.q(ctx).DeliveryExists)
}

// leased reads what a finish under a lease did: stored, or the row is
// gone (no error), or another worker holds it now (batchworker.ErrLeaseLost).
func leased(ctx context.Context, n int64, err error, id uuid.UUID, exists func(context.Context, uuid.UUID) (bool, error)) error {
	if err != nil || n == 1 {
		return err
	}
	if there, err := exists(ctx, id); err != nil || there {
		return cmp.Or(err, batchworker.ErrLeaseLost)
	}
	return nil
}

// Deliveries implements integrations.Store.
func (s *Store) Deliveries(ctx context.Context, integrationID, before uuid.UUID, limit int) ([]integrations.Delivery, error) {
	return toDeliveries(s.q(ctx).DeliveriesOf(ctx, gen.DeliveriesOfParams{IntegrationID: integrationID, ID: before, Limit: safecast.IntToInt32(min(limit, 1000))}))
}

// DeleteDeliveriesBefore implements integrations.Store.
func (s *Store) DeleteDeliveriesBefore(ctx context.Context, t time.Time) (int64, error) {
	return s.q(ctx).DeleteDeliveriesBefore(ctx, t)
}
