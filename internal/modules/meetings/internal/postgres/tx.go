// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package postgres stores the meetings module's data in its PostgreSQL
// schema "meetings", through the queries sqlc generates into gen. Events
// go into rho-kit's outbox in the transaction of their change.
package postgres

import (
	"context"
	"embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/postgres/gen"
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
		panic("meetings/postgres: " + err.Error()) // only a wrong literal above
	}
	return sub
}

// Store implements meetings.Store.
type Store struct {
	pool   *pgxbackend.Pool
	events *outbox.Writer
}

// NewStore returns a store on pool that writes events through events.
func NewStore(pool *pgxbackend.Pool, events *outbox.Writer) *Store {
	return &Store{pool: pool, events: events}
}

// InTx implements meetings.Store: fn runs in a transaction carried by its ctx,
// or in a savepoint of the caller's (rho-kit's Pool.InTx).
func (s *Store) InTx(ctx context.Context, fn func(context.Context, meetings.Store) error) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error { return fn(ctx, s) })
}

// q is the queries on ctx's transaction, else on the pool.
func (s *Store) q(ctx context.Context) *gen.Queries { return gen.New(s.pool.Querier(ctx)) }

// Emit implements meetings.Store: {"type":"meeting_import.updated",
// "channelId":"…","feedId":"…"} on the channel's realtime channel; a
// change of no channel ({"type":"meeting_apps.changed"}) to everyone
// signed in.
func (s *Store) Emit(ctx context.Context, c meetings.Change) error {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return errors.New("meetings/postgres: Emit outside InTx")
	}
	out, topic := map[string]string{"type": c.Type}, chat.PublicChannels
	if c.ChannelID != (uuid.UUID{}) {
		out["channelId"], topic = c.ChannelID.String(), chat.ChannelTopic(c.ChannelID)
	}
	if c.FeedID != (uuid.UUID{}) {
		out["feedId"] = c.FeedID.String()
	}
	payload, err := json.Marshal(out, json.Deterministic(true))
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	err = s.events.Write(ctx, outbox.Live(topic, c.Type, payload))
	if err != nil {
		return fmt.Errorf("write event: %w", err)
	}
	return nil
}

// mapErr turns "no rows" into ErrNotFound.
func mapErr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return meetings.ErrNotFound
	}
	return err
}

func one(rows int64, err error) error {
	if err != nil {
		return mapErr(err)
	}
	if rows == 0 {
		return meetings.ErrNotFound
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
