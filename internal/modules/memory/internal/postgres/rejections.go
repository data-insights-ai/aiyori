// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/postgres/gen"
)

// InsertRejection implements memory.Store.
func (s *Store) InsertRejection(ctx context.Context, r memory.Rejection) error {
	return s.q(ctx).InsertRejection(ctx, gen.InsertRejectionParams{
		EntryID: r.EntryID, WorkflowRun: r.WorkflowRunID, ChannelID: r.ChannelID, RejectedAt: r.At,
	})
}

// Rejection implements memory.Store.
func (s *Store) Rejection(ctx context.Context, entryID uuid.UUID) (memory.Rejection, error) {
	r, err := s.q(ctx).Rejection(ctx, entryID)
	if err != nil {
		return memory.Rejection{}, mapErr(err)
	}
	return memory.Rejection{EntryID: r.EntryID, WorkflowRunID: r.WorkflowRun, ChannelID: r.ChannelID, At: r.RejectedAt}, nil
}

// ForgetRejections implements memory.Store.
func (s *Store) ForgetRejections(ctx context.Context, before time.Time) error {
	return s.q(ctx).ForgetRejections(ctx, before)
}
