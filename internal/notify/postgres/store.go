// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package postgres stores the notify module's data in its PostgreSQL
// schema "notify", through the queries sqlc generates into gen.
package postgres

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/availability"
	"github.com/data-insights-ai/aiyori/internal/notify/fanout"
	"github.com/data-insights-ai/aiyori/internal/notify/inbox"
	"github.com/data-insights-ai/aiyori/internal/notify/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Migrations returns the module's migrations for the migrate role.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		panic("notify/postgres: " + err.Error()) // only a wrong literal above
	}
	return sub
}

// The store is every part's.
var (
	_ inbox.Store        = (*Store)(nil)
	_ preferences.Store  = (*Store)(nil)
	_ availability.Store = (*Store)(nil)
	_ fanout.Store       = (*Store)(nil)
)

// Store implements notify.Store. Events go into rho-kit's outbox in the
// same transaction, so a rolled-back change sends nothing.
type Store struct {
	pool   *pgxbackend.Pool
	events *outbox.Writer
}

// Option changes a Store.
type Option func(*Store)

// NewStore returns a store on pool that writes events through events.
func NewStore(pool *pgxbackend.Pool, events *outbox.Writer, opts ...Option) *Store {
	s := &Store{pool: pool, events: events}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// InTx implements notify.Store: fn runs in a transaction carried by its ctx,
// or in a savepoint of the caller's (rho-kit's Pool.InTx).
func (s *Store) InTx(ctx context.Context, fn func(context.Context, notify.Store) error) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error { return fn(ctx, s) })
}

// q is the queries on ctx's transaction, else on the pool.
func (s *Store) q(ctx context.Context) *gen.Queries { return gen.New(s.pool.Querier(ctx)) }

// Emit implements notify.Store.
func (s *Store) Emit(ctx context.Context, e notify.Event) error {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return errors.New("notify/postgres: Emit outside InTx")
	}
	payload, err := e.Payload()
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	err = s.events.Write(ctx, outbox.Live(e.Topic, string(e.Type), payload))
	if err != nil {
		return fmt.Errorf("write event: %w", err)
	}
	return nil
}

func nullable(id uuid.UUID) *uuid.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	return &id
}

func text[T ~string](s T) *string {
	if s == "" {
		return nil
	}
	v := string(s)
	return &v
}

func optionalTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
