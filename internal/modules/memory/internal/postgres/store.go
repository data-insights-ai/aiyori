// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package postgres stores the memory module's data in its PostgreSQL
// schema "memory", through the queries sqlc generates into gen.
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

	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

//go:embed rights.txt rights-work.txt
var rightsFiles embed.FS

// Rights holds what the api.s and the work role.s logins may do in the
// schema (module.Schema.Rights).
func Rights() fs.FS { return rightsFiles }

// Migrations returns the module's migrations for the migrate role.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		panic("memory/postgres: " + err.Error()) // only a wrong literal above
	}
	return sub
}

// Store implements memory.Store. Events go into rho-kit's outbox in the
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

// InTx implements memory.Store: fn runs in a transaction carried by its ctx,
// or in a savepoint of the caller's (rho-kit's Pool.InTx).
func (s *Store) InTx(ctx context.Context, fn func(context.Context, memory.Store) error) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error { return fn(ctx, s) })
}

// q is the queries on ctx's transaction, else on the pool.
func (s *Store) q(ctx context.Context) *gen.Queries { return gen.New(s.pool.Querier(ctx)) }

// Emit implements memory.Store.
func (s *Store) Emit(ctx context.Context, e memory.Event) error {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return errors.New("memory/postgres: Emit outside InTx")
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

// Notify implements memory.Store: the request goes into the same
// outbox under notify's topic, which the relay hands to notify.
func (s *Store) Notify(ctx context.Context, m notify.Message) error {
	return s.events.Notify(ctx, m)
}

func mapErr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return memory.ErrNotFound
	}
	return err
}

func one(rows int64, err error) error {
	if err != nil {
		return err
	}
	if rows == 0 {
		return memory.ErrNotFound
	}
	return nil
}

// idPtr and idOf map the zero UUID to NULL and back.
func idPtr(id uuid.UUID) *uuid.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	return &id
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// limit32 bounds a list limit for the int32 the queries take.
func limit32(n int) int32 { return safecast.IntToInt32(min(max(n, 0), 1000)) }
