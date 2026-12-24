// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/postgres/gen"
)

// Unindexed implements documents.Store.
func (s *Store) Unindexed(ctx context.Context, schema, limit int) ([]uuid.UUID, error) {
	return s.q(ctx).UnindexedDocuments(ctx, gen.UnindexedDocumentsParams{TreeSchema: safecast.IntToInt32(schema), RowLimit: safecast.IntToInt32(limit)})
}

// SetIndex implements documents.Store.
func (s *Store) SetIndex(ctx context.Context, d documents.Document, x documents.Index) error {
	p := gen.SetIndexParams{DocumentID: d.ID, Version: safecast.IntToInt32(d.Version), Words: vector(x.Words)}
	for _, piece := range x.Pieces {
		p.Places = append(p.Places, safecast.IntToInt32(piece.Place))
		p.Texts = append(p.Texts, piece.Text)
		p.Folded = append(p.Folded, piece.Folded)
	}
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		n, err := q.MarkIndexed(ctx, gen.MarkIndexedParams{ID: d.ID, UpdatedAt: d.UpdatedAt})
		if err != nil || n == 0 { // changed, deleted or indexed meanwhile
			return err
		}
		return q.SetIndex(ctx, p)
	})
}

// vector writes words as a tsvector's text. A word's places say only how
// often it stands in the document, which ts_rank reads from them.
func vector(words map[string]int) string {
	var b strings.Builder
	for w, times := range words {
		b.WriteString(" '" + w + "'")
		for i := range times {
			b.WriteByte(":,"[min(i, 1)])
			b.WriteString(strconv.Itoa(i + 1))
		}
	}
	return b.String()
}

// Find implements documents.Store.
func (s *Store) Find(ctx context.Context, f documents.Found) ([]documents.Hit, error) {
	p := gen.FindDocumentsParams{
		Query: query(f), AnyQuery: joined(f, " | "), ByRank: f.ByRank, Least: 1, ChannelIds: f.ChannelIDs,
		Since: timePtr(f.Since), Until: timePtr(f.Until), RowLimit: safecast.IntToInt32(f.Limit),
	}
	if !f.Any {
		p.Least = safecast.IntToInt32(len(f.Phrases))
	}
	for _, phrase := range f.Phrases {
		p.Queries = append(p.Queries, search.TSQuery(phrase, false))
		p.Patterns = append(p.Patterns, documents.Pattern(phrase))
	}
	rows, err := s.q(ctx).FindDocuments(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]documents.Hit, len(rows))
	for i, r := range rows {
		out[i] = documents.Hit{
			Document: documents.Document{ID: r.ID, ChannelID: r.ChannelID, MessageID: r.MessageID, Title: r.Title, UpdatedAt: r.UpdatedAt},
			Match:    documents.Match{Found: int(r.Found), Place: int(r.Place), Text: r.Text},
		}
	}
	return out, nil
}

// Behind implements documents.Store.
func (s *Store) Behind(ctx context.Context, f documents.Found, bytes int) ([]uuid.UUID, error) {
	return s.q(ctx).DocumentsBehind(ctx, gen.DocumentsBehindParams{
		Query: joined(f, " | "), Bytes: safecast.IntToInt32(bytes), ChannelIds: f.ChannelIDs, Since: timePtr(f.Since), Until: timePtr(f.Until),
		RowLimit: safecast.IntToInt32(f.Limit),
	})
}

// query is what a document's words must meet before its phrases are looked
// at.
func query(f documents.Found) string {
	if f.Any {
		return joined(f, " | ")
	}
	return joined(f, " & ")
}

func joined(f documents.Found, by string) string {
	terms := make([]string, len(f.Phrases))
	for i, p := range f.Phrases {
		terms[i] = "(" + search.TSQuery(p, false) + ")"
	}
	return strings.Join(terms, by)
}

// timePtr maps the zero time to NULL.
func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
