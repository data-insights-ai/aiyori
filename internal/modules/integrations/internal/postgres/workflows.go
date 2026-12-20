// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/postgres/gen"

	"github.com/bds421/rho-kit/core/v2/safecast"
)

// generation is a workflow row's generation as its column holds it; NULL
// for every other integration.
func generation(i integrations.Integration) pgtype.Int4 {
	return pgtype.Int4{Int32: safecast.IntToInt32(min(i.Generation, 1<<30)), Valid: i.WorkflowID != (uuid.UUID{})}
}

// WorkflowRow implements integrations.Store.
func (s *Store) WorkflowRow(ctx context.Context, workflowID uuid.UUID) (integrations.Integration, error) {
	r, err := s.q(ctx).WorkflowRow(ctx, &workflowID)
	if err != nil {
		return integrations.Integration{}, mapErr(err)
	}
	return toIntegration(r), nil
}

// WorkflowEndpoint implements integrations.Store.
func (s *Store) WorkflowEndpoint(ctx context.Context, workflowID uuid.UUID, url string) (integrations.Integration, error) {
	r, err := s.q(ctx).WorkflowEndpoint(ctx, gen.WorkflowEndpointParams{WorkflowID: &workflowID, Url: &url})
	if err != nil {
		return integrations.Integration{}, mapErr(err)
	}
	return toIntegration(r), nil
}

// WorkflowEndpoints implements integrations.Store.
func (s *Store) WorkflowEndpoints(ctx context.Context, workflowID uuid.UUID) ([]integrations.Integration, error) {
	return toIntegrations(s.q(ctx).WorkflowEndpoints(ctx, &workflowID))
}

// InsertWorkflowRow implements integrations.Store.
func (s *Store) InsertWorkflowRow(ctx context.Context, i integrations.Integration) error {
	_, err := s.q(ctx).InsertWorkflowRow(ctx, gen.InsertWorkflowRowParams{
		ID: i.ID, Kind: string(i.Kind), Name: i.Name, AccountID: i.AccountID, Url: ptr(i.URL), TokenHash: i.TokenHash,
		SecretSalt: i.SecretSalt, Privileged: i.Privileged, CreatedBy: i.CreatedBy, CreatedAt: i.CreatedAt,
		WorkflowID: &i.WorkflowID, Generation: generation(i),
	})
	return mapErr(err)
}

// RotateWorkflowSecret implements integrations.Store.
func (s *Store) RotateWorkflowSecret(ctx context.Context, workflowID uuid.UUID, generationNo int, salt []byte) error {
	return one(s.q(ctx).RotateWorkflowSecret(ctx, gen.RotateWorkflowSecretParams{
		WorkflowID: &workflowID, Generation: generation(integrations.Integration{WorkflowID: workflowID, Generation: generationNo}), SecretSalt: salt,
	}))
}

// DeleteWorkflowRows implements integrations.Store: the rows take their
// deliveries along (ON DELETE CASCADE); the bodies go with them.
func (s *Store) DeleteWorkflowRows(ctx context.Context, workflowID uuid.UUID) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		if _, err := s.q(ctx).DeleteWorkflowRows(ctx, &workflowID); err != nil {
			return err
		}
		return s.q(ctx).DeleteWorkflowReceived(ctx, workflowID)
	})
}

// InsertReceived implements integrations.Store.
func (s *Store) InsertReceived(ctx context.Context, r integrations.Received) error {
	return s.q(ctx).InsertReceived(ctx, gen.InsertReceivedParams{ID: r.ID, WorkflowID: r.WorkflowID, Body: r.Body, CreatedAt: r.CreatedAt})
}

// Received implements integrations.Store.
func (s *Store) Received(ctx context.Context, id uuid.UUID) (integrations.Received, error) {
	r, err := s.q(ctx).Received(ctx, id)
	if err != nil {
		return integrations.Received{}, mapErr(err)
	}
	return integrations.Received{ID: r.ID, WorkflowID: r.WorkflowID, Body: r.Body, CreatedAt: r.CreatedAt}, nil
}

// DeleteReceived implements integrations.Store.
func (s *Store) DeleteReceived(ctx context.Context, id uuid.UUID) error {
	return s.q(ctx).DeleteReceived(ctx, id)
}

// DeleteReceivedBefore implements integrations.Store.
func (s *Store) DeleteReceivedBefore(ctx context.Context, t time.Time) (int64, error) {
	return s.q(ctx).DeleteReceivedBefore(ctx, t)
}

// InsertCall implements integrations.Store.
func (s *Store) InsertCall(ctx context.Context, d integrations.Delivery) (bool, error) {
	n, err := s.q(ctx).InsertCall(ctx, gen.InsertCallParams{ID: d.ID, IntegrationID: d.IntegrationID, NextAttemptAt: d.NextAttemptAt, Body: d.Body})
	return n == 1, mapErr(err)
}

// DeliveryByID implements integrations.Store.
func (s *Store) DeliveryByID(ctx context.Context, id uuid.UUID) (integrations.Delivery, error) {
	r, err := s.q(ctx).DeliveryByID(ctx, id)
	if err != nil {
		return integrations.Delivery{}, mapErr(err)
	}
	return toDelivery(r), nil
}
