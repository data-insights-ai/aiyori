// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package postgres stores the encryption module's data in its PostgreSQL
// schema "encryption", through the queries sqlc generates into gen; one
// Store serves the stores of the account, devices and groups parts.
package postgres

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/account"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/devices"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/mlsgroups"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

//go:embed rights.txt
var rightsFiles embed.FS

// Rights holds what the api's login may do in the schema.
func Rights() fs.FS { return rightsFiles }

// Migrations returns the module's migrations for the migrate role.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		panic("encryption/postgres: " + err.Error()) // only a wrong literal above
	}
	return sub
}

// Store keeps the module's data; Account, Devices and Groups are its
// parts' stores. Events go into rho-kit's outbox in the same transaction.
type Store struct {
	pool   *pgxbackend.Pool
	events *outbox.Writer
}

// NewStore returns a store on pool that writes events through events.
func NewStore(pool *pgxbackend.Pool, events *outbox.Writer) *Store {
	return &Store{pool: pool, events: events}
}

// Account is the account part's store.
func (s *Store) Account() account.Store { return accountStore{s} }

// Devices is the devices part's store.
func (s *Store) Devices() devices.Store { return deviceStore{s} }

// Groups is the groups part's store.
func (s *Store) Groups() mlsgroups.Store { return groupStore{s} }

// inTx runs fn in a transaction carried by its ctx, or in a savepoint of
// the caller's (rho-kit's Pool.InTx).
func (s *Store) inTx(ctx context.Context, fn func(context.Context, *Store) error) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error { return fn(ctx, s) })
}

// q is the queries on ctx's transaction, else on the pool.
func (s *Store) q(ctx context.Context) *gen.Queries { return gen.New(s.pool.Querier(ctx)) }

// Emit implements encryption.Emitter.
func (s *Store) Emit(ctx context.Context, e encryption.Event) error {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return errors.New("encryption/postgres: Emit outside a transaction")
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
		return encryption.ErrNotFound
	}
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == "23505" {
		return fmt.Errorf("%w: it exists", encryption.ErrConflict)
	}
	return err
}
