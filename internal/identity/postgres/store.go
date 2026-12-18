// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package postgres stores the identity module's data in its PostgreSQL
// schema "identity", through the queries sqlc generates into gen.
package postgres

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"

	"github.com/bds421/rho-kit/core/v2/redact"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Migrations returns the module's migrations for the migrate role.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		panic("identity/postgres: " + err.Error()) // only a wrong literal above
	}
	return sub
}

// Store implements identity.Store. Events go into rho-kit's outbox in the
// same transaction, so a rolled-back change sends nothing.
type Store struct {
	pool   *pgxbackend.Pool
	events *outbox.Writer
	// accountsOnly reads accounts through identity.accounts, without their
	// address and handle (WithAccountsOnly).
	accountsOnly bool
}

// Option changes a Store.
type Option func(*Store)

// WithOutbox writes events through events.
// A store without it (the invite role) cannot emit.
func WithOutbox(events *outbox.Writer) Option {
	return func(s *Store) {
		s.events = events
	}
}

// WithAccountsOnly makes the store read accounts without their address and
// WebAuthn handle, through identity.accounts: the work role's login may
// read nothing else of them. Such a store answers only the reads of
// accounts by id, all of them, their profiles, guests' terms and a
// key's limits.
func WithAccountsOnly() Option {
	return func(s *Store) { s.accountsOnly = true }
}

// NewStore returns a store on pool.
func NewStore(pool *pgxbackend.Pool, opts ...Option) *Store {
	s := &Store{pool: pool}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// InTx implements identity.Store: fn runs in a transaction carried by its ctx,
// or in a savepoint of the caller's (rho-kit's Pool.InTx).
func (s *Store) InTx(ctx context.Context, fn func(context.Context, identity.Store) error) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error { return fn(ctx, s) })
}

// q is the queries on ctx's transaction, else on the pool.
func (s *Store) q(ctx context.Context) *gen.Queries { return gen.New(s.pool.Querier(ctx)) }

// Emit implements identity.Store.
func (s *Store) Emit(ctx context.Context, e identity.Event) error {
	// Wiring mistakes: marked safe, so a command that fails on one says
	// which in its log.
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return redact.Safe("identity/postgres: Emit outside InTx")
	}
	if s.events == nil {
		return redact.Safe("identity/postgres: Emit on a store without an outbox")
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

// notFound turns "no rows" into identity.ErrNotFound.
func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.ErrNotFound
	}
	return err
}

// one returns ErrNotFound when an update touched no row.
func one(rows int64, err error, missing error) error {
	if err != nil {
		return err
	}
	if rows == 0 {
		return missing
	}
	return nil
}
