// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package postgres stores the shares module's data in its PostgreSQL
// schema "shares", through the queries sqlc generates into gen. Events
// go into rho-kit's outbox in the transaction of their change.
package postgres

import (
	"cmp"
	"context"
	"embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/runtime/v2/batchworker"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/shares"
	"github.com/data-insights-ai/aiyori/internal/modules/shares/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

//go:embed rights.txt
var rightsFiles embed.FS

// Rights are the grants the migrations give, checked by moduletest.
func Rights() fs.FS { return rightsFiles }

// Migrations returns the module's migrations for the migrate role.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		panic("shares/postgres: " + err.Error()) // only a wrong literal above
	}
	return sub
}

// Store implements shares.Store.
type Store struct {
	pool   *pgxbackend.Pool
	events *outbox.Writer
}

// NewStore returns a store on pool that writes events through events.
func NewStore(pool *pgxbackend.Pool, events *outbox.Writer) *Store {
	return &Store{pool: pool, events: events}
}

// InTx implements shares.Store: fn runs in a transaction carried by its ctx,
// or in a savepoint of the caller's (rho-kit's Pool.InTx).
func (s *Store) InTx(ctx context.Context, fn func(context.Context, shares.Store) error) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error { return fn(ctx, s) })
}

// q is the queries on ctx's transaction, else on the pool.
func (s *Store) q(ctx context.Context) *gen.Queries { return gen.New(s.pool.Querier(ctx)) }

// Emit implements shares.Store: {"type":"share.changed","channelId":"…"}
// on the channel's realtime channel.
func (s *Store) Emit(ctx context.Context, channelID uuid.UUID) error {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return errors.New("shares/postgres: Emit outside InTx")
	}
	payload, err := json.Marshal(map[string]string{"type": shares.EventChanged, "channelId": channelID.String()}, json.Deterministic(true))
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	err = s.events.Write(ctx, outbox.Live(chat.ChannelTopic(channelID), shares.EventChanged, payload))
	if err != nil {
		return fmt.Errorf("write event: %w", err)
	}
	return nil
}

// mapErr turns "no rows" into ErrNotFound.
func mapErr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return shares.ErrNotFound
	}
	return err
}

func one(rows int64, err error) error {
	if err != nil {
		return mapErr(err)
	}
	if rows == 0 {
		return shares.ErrNotFound
	}
	return nil
}

func ptr[T comparable](v T) *T {
	var zero T
	if v == zero {
		return nil
	}
	return &v
}

// version is a peer's protocolVersion as its column keeps it: NULL for
// none, which means 1.
func version(v int) pgtype.Int4 {
	return pgtype.Int4{Int32: safecast.IntToInt32(v), Valid: v >= 1}
}

func statusCode(code int) pgtype.Int4 {
	return pgtype.Int4{Int32: safecast.IntToInt32(min(max(code, 0), 999)), Valid: code != 0}
}

// leased tells an outcome stored (n is 1) from a lease that ran out
// (batchworker.ErrLeaseLost: the row is there, claimed again) and a row
// that went with its share (no error).
func leased(ctx context.Context, n int64, err error, id uuid.UUID, exists func(context.Context, uuid.UUID) (bool, error)) error {
	if err != nil || n == 1 {
		return err
	}
	if there, err := exists(ctx, id); err != nil || there {
		return cmp.Or(err, batchworker.ErrLeaseLost)
	}
	return nil
}
