// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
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

// ForgetRequester implements assistant.RunHistory.
func (s *Store) ForgetRequester(ctx context.Context, requestedBy uuid.UUID) (int, error) {
	if err := s.q(ctx).ForgetAnswerPreviewsOf(ctx, requestedBy); err != nil {
		return 0, err
	}
	if err := s.q(ctx).ForgetToolGrantsOf(ctx, requestedBy); err != nil {
		return 0, err
	}
	n, err := s.q(ctx).ForgetRequester(ctx, requestedBy)
	return int(n), err
}

// ForgetRequestersBefore implements assistant.RunHistory.
func (s *Store) ForgetRequestersBefore(ctx context.Context, before time.Time, limit int) (int, error) {
	if err := s.q(ctx).ForgetAnswerPreviewsBefore(ctx, before); err != nil {
		return 0, err
	}
	if err := s.q(ctx).ForgetToolGrantsBefore(ctx, before); err != nil {
		return 0, err
	}
	n, err := s.q(ctx).ForgetRequestersBefore(ctx, gen.ForgetRequestersBeforeParams{Before: before, Batch: int64(limit)})
	return int(n), err
}
