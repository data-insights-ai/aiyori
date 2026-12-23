// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package search

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/schema"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
)

// minWorkspaceWord is the shortest word the workspace search matches by
// its words: a question's short words ("we", "a") match nearly every
// message; its vector carries them.
const minWorkspaceWord = 3

// SearchWorkspace implements chat/search.Store: by any of the words through the
// index chat.message_search, and by the vectors of chat.message_embeddings,
// in a transaction of its own with the search timeout.
func (s *Store) SearchWorkspace(ctx context.Context, p search.WorkspaceParams) (byWords, byMeaning []search.SearchHit, err error) {
	err = s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		if err := q.SetSearchTimeout(ctx, fmt.Sprintf("%dms", max(s.timeout.Milliseconds(), 1))); err != nil {
			return fmt.Errorf("set search timeout: %w", err)
		}
		limit := safecast.IntToInt32(min(p.Limit, 1000))
		var err error
		if query := anyWord(p.Words); query != "" {
			if byWords, err = workspaceText(ctx, q, p, query, limit); err != nil {
				return err
			}
		}
		if len(p.Vector) > 0 {
			byMeaning, err = workspaceVectors(ctx, q, p, limit)
		}
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	return byWords, byMeaning, nil
}

func workspaceText(ctx context.Context, q *gen.Queries, p search.WorkspaceParams, query string, limit int32) ([]search.SearchHit, error) {
	rows, err := q.WorkspaceText(ctx, gen.WorkspaceTextParams{
		Query: query, Audience: p.Audience.IDs, PublicOnly: p.Audience.PublicOnly, PublicReads: p.Audience.PublicReads,
		ChannelIds: schema.NonNil(p.ChannelIDs), AuthorIds: schema.NonNil(p.AuthorIDs),
		Since: schema.Time(p.Since), Until: schema.Time(p.Until), HasFile: p.HasFile, InThread: p.InThread, MaxHits: limit,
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

func workspaceVectors(ctx context.Context, q *gen.Queries, p search.WorkspaceParams, limit int32) ([]search.SearchHit, error) {
	rows, err := q.WorkspaceVectors(ctx, gen.WorkspaceVectorsParams{
		Query: vectorText(p.Vector), Model: p.Model,
		Audience: p.Audience.IDs, PublicOnly: p.Audience.PublicOnly, PublicReads: p.Audience.PublicReads,
		ChannelIds: schema.NonNil(p.ChannelIDs), AuthorIds: schema.NonNil(p.AuthorIDs),
		Since: schema.Time(p.Since), Until: schema.Time(p.Until), HasFile: p.HasFile, InThread: p.InThread, MaxHits: limit,
	})
	if err != nil {
		return nil, err
	}
	out := make([]search.SearchHit, len(rows))
	for i, r := range rows {
		out[i] = search.SearchHit{Rank: 1 - r.Distance, Message: schema.Message(r.ChatMessage)}
	}
	return out, nil
}

// anyWord joins the words of at least minWorkspaceWord letters with OR,
// each quoted and as a prefix, as tsquery does with AND; "" when none
// is long enough.
func anyWord(words []string) string {
	var long []string
	for _, w := range words {
		if utf8.RuneCountInString(w) >= minWorkspaceWord {
			long = append(long, w)
		}
	}
	if len(long) == 0 {
		return ""
	}
	return strings.ReplaceAll(tsquery(long), " & ", " | ")
}

// vectorText is a vector as pgvector reads it: "[0.1,0.2]".
func vectorText(v []float32) string {
	var b strings.Builder
	b.WriteByte('[')
	for i, x := range v {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatFloat(float64(x), 'g', -1, 32))
	}
	b.WriteByte(']')
	return b.String()
}

// CitableMessages implements chat/search.Store.
func (s *Store) CitableMessages(ctx context.Context, audience search.Audience, ids []uuid.UUID) ([]uuid.UUID, error) {
	return s.q(ctx).CitableMessages(ctx, gen.CitableMessagesParams{
		Ids: ids, Audience: audience.IDs, PublicOnly: audience.PublicOnly, PublicReads: audience.PublicReads,
	})
}

// QueuedEmbeddings implements chat/search.Store.
func (s *Store) QueuedEmbeddings(ctx context.Context, skip []search.Pair, limit int) ([]search.Queued, error) {
	pairs := make([]string, len(skip))
	for i, p := range skip {
		pairs[i] = p.ChannelID.String() + "/" + p.AuthorID.String()
	}
	rows, err := s.q(ctx).QueuedEmbeddings(ctx, gen.QueuedEmbeddingsParams{Skip: pairs, MaxRows: safecast.IntToInt32(min(limit, 1000))})
	if err != nil {
		return nil, err
	}
	out := make([]search.Queued, len(rows))
	for i, r := range rows {
		out[i] = search.Queued{
			MessageID: r.MessageID, QueuedAt: r.QueuedAt, ChannelID: r.ChannelID, Direct: r.Kind == string(chat.KindDirect),
			AuthorID: r.AuthorID, Version: int(r.TextVersion),
		}
	}
	return out, nil
}

// DropQueued implements chat/search.Store.
func (s *Store) DropQueued(ctx context.Context, queued []search.Queued) error {
	p := gen.DropQueuedParams{Ids: make([]uuid.UUID, len(queued)), QueuedAts: make([]time.Time, len(queued))}
	for i, q := range queued {
		p.Ids[i], p.QueuedAts[i] = q.MessageID, q.QueuedAt
	}
	return s.q(ctx).DropQueued(ctx, p)
}

// SaveEmbedding implements chat/search.Store through chat.save_embedding, the
// only way a login writes a vector.
func (s *Store) SaveEmbedding(ctx context.Context, e search.Embedding, current string, at time.Time) (bool, error) {
	return s.q(ctx).SaveEmbedding(ctx, gen.SaveEmbeddingParams{
		MessageID: e.Queued.MessageID, TextVersion: safecast.IntToInt32(e.Queued.Version), Model: e.Model, CurrentModel: current,
		Embedding: vectorText(e.Vector), QueuedAt: e.Queued.QueuedAt, At: at,
	})
}

// ResetEmbeddings implements chat/search.Store.
func (s *Store) ResetEmbeddings(ctx context.Context, at time.Time) error {
	return s.q(ctx).ResetEmbeddings(ctx, at)
}
