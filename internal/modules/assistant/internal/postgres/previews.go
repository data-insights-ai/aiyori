// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/review"
)

// PutAnswerPreview keeps a held answer's finished text, once: the work
// role's, which may not change it after.
func (s *Store) PutAnswerPreview(ctx context.Context, replyID uuid.UUID, text string, at time.Time) error {
	return s.q(ctx).PutAnswerPreview(ctx, gen.PutAnswerPreviewParams{ReplyID: replyID, Text: text, CreatedAt: at})
}

// AnswerPreview is a held answer's text with the person its run's grant
// is for; assistant.ErrNotFound without one.
func (s *Store) AnswerPreview(ctx context.Context, replyID uuid.UUID) (review.Preview, error) {
	row, err := s.q(ctx).AnswerPreview(ctx, replyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return review.Preview{}, assistant.ErrNotFound
	}
	if err != nil {
		return review.Preview{}, err
	}
	p := review.Preview{
		ReplyID: row.ReplyID, Text: row.Text, CreatedAt: row.CreatedAt, For: row.RequestedBy, AssistantID: row.AssistantID,
		ChannelID: maybe.Value(row.ChannelID),
	}
	if row.Decision != nil {
		p.Decision = review.Decision(*row.Decision)
	}
	if row.DecidedAt != nil {
		p.DecidedAt = *row.DecidedAt
	}
	return p, nil
}

// DecideAnswerPreview records the person's decision on exactly the text
// they saw, once; false when it is decided or its text is another.
func (s *Store) DecideAnswerPreview(ctx context.Context, replyID uuid.UUID, text string, d review.Decision, at time.Time) (bool, error) {
	n, err := s.q(ctx).DecideAnswerPreview(ctx, gen.DecideAnswerPreviewParams{ReplyID: replyID, Text: text, Decision: new(string(d)), DecidedAt: &at})
	return n == 1, err
}
