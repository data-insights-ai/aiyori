// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package postgres stores the drafts module's data in its PostgreSQL
// schema "drafts", through the queries sqlc generates into gen.
package postgres

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

//go:embed rights.txt
var rightsFiles embed.FS

// Rights holds what the api's login may do in the
// schema (module.Schema.Rights).
func Rights() fs.FS { return rightsFiles }

// Migrations returns the module's migrations for the migrate role.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		panic("drafts/postgres: " + err.Error()) // only a wrong literal above
	}
	return sub
}

// Store implements drafts.Store. Events go into rho-kit's outbox in the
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

// InTx implements drafts.Store: fn runs in a transaction carried by its ctx,
// or in a savepoint of the caller's (rho-kit's Pool.InTx).
func (s *Store) InTx(ctx context.Context, fn func(context.Context, drafts.Store) error) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error { return fn(ctx, s) })
}

// q is the queries on ctx's transaction, else on the pool.
func (s *Store) q(ctx context.Context) *gen.Queries { return gen.New(s.pool.Querier(ctx)) }

// Emit implements drafts.Store.
func (s *Store) Emit(ctx context.Context, e drafts.Event) error {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return errors.New("drafts/postgres: Emit outside InTx")
	}
	payload, err := e.Payload()
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	err = s.events.Write(ctx, outbox.Live(e.Topic(), string(e.Type), payload))
	if err != nil {
		return fmt.Errorf("write event: %w", err)
	}
	return nil
}

func mapErr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return drafts.ErrNotFound
	}
	return err
}

// idPtr and idOf map the zero UUID to NULL and back.
func idPtr(id uuid.UUID) *uuid.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	return &id
}

// listKey is a listing's cursor key as the queries take it.
type listKey struct {
	continues bool
	at        time.Time
	id        uuid.UUID
}

func keyOf(l module.Listing) listKey {
	if l.After == nil {
		return listKey{}
	}
	return listKey{continues: true, at: l.After.At, id: l.After.ID}
}

// limit32 bounds a list limit for the int32 the queries take.
func limit32(n int) int32 { return safecast.IntToInt32(min(max(n, 0), 1000)) }
