// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package search

import (
	"context"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/schema"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
)

// Search implements chat/search.Store: by the words through the index
// chat.message_search when there are any, else by the filters alone, in
// a transaction of its own with the search timeout.
func (s *Store) Search(ctx context.Context, p search.SearchParams) (hits []search.SearchHit, err error) {
	err = s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		if err := q.SetSearchTimeout(ctx, fmt.Sprintf("%dms", max(s.timeout.Milliseconds(), 1))); err != nil {
			return fmt.Errorf("set search timeout: %w", err)
		}
		limit := safecast.IntToInt32(min(p.Limit, 1000))
		var err error
		if len(p.Words) == 0 {
			hits, err = searchFiltered(ctx, q, p, limit)
		} else {
			hits, err = searchText(ctx, q, p, limit)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return hits, nil
}

// ChannelIDsByName implements chat/search.Store.
func (s *Store) ChannelIDsByName(ctx context.Context, names []string) ([]uuid.UUID, error) {
	return s.q(ctx).ChannelIDsByName(ctx, names)
}

func searchText(ctx context.Context, q *gen.Queries, p search.SearchParams, limit int32) ([]search.SearchHit, error) {
	after := p.After
	if after.ID == (uuid.UUID{}) {
		after = search.SearchCursor{Rank: float32(math.Inf(1)), ID: uuid.Max()}
	}
	rows, err := q.SearchText(ctx, gen.SearchTextParams{
		Query: tsquery(p.Words), UserID: p.UserID, PublicReads: p.PublicReads, ChannelIds: schema.NonNil(p.ChannelIDs), AuthorIds: schema.NonNil(p.AuthorIDs),
		Since: schema.Time(p.Since), Until: schema.Time(p.Until), HasFile: p.HasFile, InThread: p.InThread,
		ByRank: p.ByRank, AfterRank: after.Rank, AfterID: after.ID, MaxHits: limit,
	})
	if err != nil {
		return nil, err
	}
	out := make([]search.SearchHit, len(rows))
	for i, r := range rows {
		out[i] = search.SearchHit{Rank: r.Rank, Message: schema.Message(r.ChatMessage)}
	}
	return out, nil
}

func searchFiltered(ctx context.Context, q *gen.Queries, p search.SearchParams, limit int32) ([]search.SearchHit, error) {
	after := p.After.ID
	if after == (uuid.UUID{}) {
		after = uuid.Max()
	}
	rows, err := q.SearchFiltered(ctx, gen.SearchFilteredParams{
		AfterID: after, UserID: p.UserID, PublicReads: p.PublicReads, ChannelIds: schema.NonNil(p.ChannelIDs), AuthorIds: schema.NonNil(p.AuthorIDs),
		Since: schema.Time(p.Since), Until: schema.Time(p.Until), HasFile: p.HasFile, InThread: p.InThread, MaxHits: limit,
	})
	if err != nil {
		return nil, err
	}
	out := make([]search.SearchHit, len(rows))
	for i, r := range rows {
		out[i] = search.SearchHit{Message: schema.Message(r)}
	}
	return out, nil
}

// minPrefix is the shortest word that matches as a prefix (chat's
// snippets hold the same rule); one letter matches whole words only.
const minPrefix = 2

// tsquery joins the words with AND, each quoted and, from two letters
// on, as a prefix. Quoting hands every word to the parser of chat.search
// as a whole, so a word or a phrase is split into lexemes exactly as the
// text was ("e-mail", "example.org", "release plan" as a phrase), and no
// input is syntax.
func tsquery(words []string) string {
	terms := make([]string, len(words))
	for i, w := range words {
		terms[i] = "'" + strings.ReplaceAll(strings.ReplaceAll(w, `\`, `\\`), "'", "''") + "'"
		if utf8.RuneCountInString(w) >= minPrefix {
			terms[i] += ":*"
		}
	}
	return strings.Join(terms, " & ")
}
