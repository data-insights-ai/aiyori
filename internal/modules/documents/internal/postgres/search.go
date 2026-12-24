// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/postgres/gen"
)

// Unindexed implements documents.Store.
func (s *Store) Unindexed(ctx context.Context, limit int) ([]uuid.UUID, error) {
	return s.q(ctx).UnindexedDocuments(ctx, safecast.IntToInt32(limit))
}

// SetWords implements documents.Store.
func (s *Store) SetWords(ctx context.Context, d documents.Document, words []string) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		n, err := q.MarkIndexed(ctx, gen.MarkIndexedParams{ID: d.ID, UpdatedAt: d.UpdatedAt})
		if err != nil || n == 0 { // changed or deleted meanwhile
			return err
		}
		return q.SetWords(ctx, gen.SetWordsParams{DocumentID: d.ID, Words: words})
	})
}

// Find implements documents.Store.
func (s *Store) Find(ctx context.Context, f documents.Found) ([]uuid.UUID, error) {
	return s.q(ctx).FindDocuments(ctx, gen.FindDocumentsParams{
		Query: search.TSQuery(f.Words, f.Any), ChannelIds: f.ChannelIDs, Since: timePtr(f.Since), Until: timePtr(f.Until),
		RowLimit: safecast.IntToInt32(f.Limit),
	})
}

// timePtr maps the zero time to NULL.
func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
