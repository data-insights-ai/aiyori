// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package search keeps chat's search (chat/search.Store) in the schema
// "chat": by words through the index chat.message_search, and the
// workspace search with the vectors of chat.message_embeddings and their
// queue. chat/postgres.Store embeds it.
package search

import (
	"context"
	"time"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
)

// Store implements chat/search.Store.
type Store struct {
	pool    *pgxbackend.Pool
	timeout time.Duration
}

// New returns the search on pool; one search runs at most timeout in the
// database (statement_timeout), and a longer one fails instead of
// holding a connection.
func New(pool *pgxbackend.Pool, timeout time.Duration) *Store {
	return &Store{pool: pool, timeout: timeout}
}

// q is the queries on ctx's transaction, else on the pool.
func (s *Store) q(ctx context.Context) *gen.Queries { return gen.New(s.pool.Querier(ctx)) }
