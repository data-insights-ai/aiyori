// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
)

// RunsByRequester implements assistant.RunHistory.
func (s *Store) RunsByRequester(ctx context.Context, requestedBy, before uuid.UUID, limit int) ([]runs.Run, error) {
	rows, err := s.q(ctx).RunsByRequester(ctx, gen.RunsByRequesterParams{RequestedBy: requestedBy, ID: before, Limit: safecast.IntToInt32(min(limit, 1000))})
	if err != nil {
		return nil, err
	}
	out := make([]runs.Run, len(rows))
	for i, row := range rows {
		out[i] = runs.Run{
			ID: row.ID, AssistantID: row.AssistantID, ChannelID: maybe.Value(row.ChannelID), RequestedBy: requestedBy,
			Trigger: runs.Trigger(row.Trigger), Payer: runs.Payer(row.Payer), State: chat.AnswerState(row.State),
			Usage: runs.Usage{
				Model: row.Model, InputTokens: int(row.InputTokens), OutputTokens: int(row.OutputTokens),
				CacheReadTokens: int(row.CacheReadTokens), CacheWriteTokens: int(row.CacheWriteTokens), CostUSD: row.CostUsd,
			},
			StartedAt: row.StartedAt, FinishedAt: row.FinishedAt,
		}
		if row.MessageID != nil {
			out[i].MessageID = *row.MessageID
		}
	}
	return out, nil
}

// ForgetRequester implements sandbox.RunHistory: under chat.HoldsLock,
// held shared, it reads the holds and forgets in one transaction, so a
// hold placed meanwhile either committed before it read them or waits
// until it is done (docs/explanation/legal-holds.md).
func (s *Store) ForgetRequester(ctx context.Context, requestedBy uuid.UUID, held sandbox.Holds) (int, int, error) {
	var forgot, kept int64
	err := s.inHolds(ctx, held, func(q *gen.Queries, h records.HeldScope) error {
		if err := q.ForgetAnswerPreviewsOf(ctx, requestedBy); err != nil {
			return err
		}
		if err := q.ForgetToolGrantsOf(ctx, requestedBy); err != nil {
			return err
		}
		var err error
		forgot, err = q.ForgetRequester(ctx, gen.ForgetRequesterParams{RequestedBy: []uuid.UUID{requestedBy}, Custodians: h.Custodians, HeldChannels: h.Channels})
		if err != nil {
			return err
		}
		kept, err = q.CountRunsOfRequester(ctx, requestedBy)
		return err
	})
	return int(forgot), int(kept), err
}

// Requesters implements sandbox.RunHistory.
func (s *Store) Requesters(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return s.q(ctx).Requesters(ctx, gen.RequestersParams{After: after, RowLimit: safecast.IntToInt32(limit)})
}

// ForgetErased implements sandbox.RunHistory, under the holds lock as
// ForgetRequester: the answer previews and tool grants of the accounts
// went with their erasure already.
func (s *Store) ForgetErased(ctx context.Context, erased []uuid.UUID, held sandbox.Holds) (int, error) {
	var n int64
	err := s.inHolds(ctx, held, func(q *gen.Queries, h records.HeldScope) error {
		var err error
		n, err = q.ForgetRequester(ctx, gen.ForgetRequesterParams{RequestedBy: erased, Custodians: h.Custodians, HeldChannels: h.Channels})
		return err
	})
	return int(n), err
}

// ForgetRequestersBefore implements sandbox.RunHistory, under the holds
// lock as ForgetRequester.
func (s *Store) ForgetRequestersBefore(ctx context.Context, before time.Time, held sandbox.Holds, limit int) (int, error) {
	var n int64
	err := s.inHolds(ctx, held, func(q *gen.Queries, h records.HeldScope) error {
		if err := q.ForgetAnswerPreviewsBefore(ctx, before); err != nil {
			return err
		}
		if err := q.ForgetToolGrantsBefore(ctx, before); err != nil {
			return err
		}
		var err error
		n, err = q.ForgetRequestersBefore(ctx, gen.ForgetRequestersBeforeParams{
			Before: before, Custodians: h.Custodians, HeldChannels: h.Channels, Batch: int64(limit),
		})
		return err
	})
	return int(n), err
}

// inHolds runs forget in a transaction with the holds read in it (heldIn);
// chat's records join the transaction through ctx.
func (s *Store) inHolds(ctx context.Context, held sandbox.Holds, forget func(*gen.Queries, records.HeldScope) error) error {
	return s.db.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		h, err := heldIn(ctx, q, held)
		if err != nil {
			return err
		}
		return forget(q, h)
	})
}
