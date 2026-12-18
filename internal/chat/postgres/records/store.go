// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package records keeps what chat keeps of a person and for how long
// (chat/records.Store) in the schema "chat": retention, legal holds, a
// person's export and erasure, and a demo visitor's trace.
// chat/postgres.Store embeds it, so the steps run in the caller's
// transaction (InTx).
package records

import (
	"context"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/schema"
)

// Store implements the records part of chat's Store.
type Store struct {
	pool *pgxbackend.Pool
	// keys find an erased voter's filed choice on an open anonymous poll.
	keys schema.VoterKeys
}

// New returns the records on pool, with the anonymous polls' voter keys.
func New(pool *pgxbackend.Pool, keys schema.VoterKeys) *Store { return &Store{pool: pool, keys: keys} }

// q is the queries on ctx's transaction, else on the pool.
func (s *Store) q(ctx context.Context) *gen.Queries { return gen.New(s.pool.Querier(ctx)) }

// EmbeddingsOf implements chat.Store.
func (s *Store) EmbeddingsOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]chat.EmbeddingInfo, error) {
	rows, err := s.q(ctx).EmbeddingsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]chat.EmbeddingInfo, len(rows))
	for _, r := range rows {
		out[r.MessageID] = chat.EmbeddingInfo{Model: r.Model, EmbeddedAt: r.EmbeddedAt}
	}
	return out, nil
}
