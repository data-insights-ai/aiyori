// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package postgres stores the scanning module's settings in its PostgreSQL
// schema "scanning", through the queries sqlc generates into gen. Its event
// goes into rho-kit's outbox in the transaction of its change.
package postgres

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/scanning"
	"github.com/data-insights-ai/aiyori/internal/modules/scanning/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

//go:embed rights.txt
var rightsFiles embed.FS

// Rights holds what the api's login may do in the schema
// (module.Schema.Rights).
func Rights() fs.FS { return rightsFiles }

// Migrations returns the module's migrations for the migrate role.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		panic("scanning/postgres: " + err.Error()) // only a wrong literal above
	}
	return sub
}

// Store implements scanning.Store.
type Store struct {
	pool   *pgxbackend.Pool
	events *outbox.Writer
}

// NewStore returns a store on pool that writes events through events.
func NewStore(pool *pgxbackend.Pool, events *outbox.Writer) *Store {
	return &Store{pool: pool, events: events}
}

var _ scanning.Store = (*Store)(nil)

// q is the queries on ctx's transaction, else on the pool.
func (s *Store) q(ctx context.Context) *gen.Queries { return gen.New(s.pool.Querier(ctx)) }

// Config implements scanning.Store.
func (s *Store) Config(ctx context.Context) (scanning.Config, error) {
	r, err := s.q(ctx).Settings(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return scanning.Config{}, scanning.ErrNotFound
	}
	if err != nil {
		return scanning.Config{}, err
	}
	return scanning.Config{
		Mode: scanning.Mode(r.Mode), URL: r.Url, MaxSize: r.MaxSize, OverLimit: scanning.OverLimit(r.OverLimit),
		Unreachable: scanning.Unreachable(r.Unreachable), ReleaseAfter: time.Duration(r.ReleaseAfter) * time.Second,
		BackfillPerMinute: int(r.BackfillPerMinute), UpdatedBy: r.UpdatedBy, UpdatedAt: r.UpdatedAt,
	}, nil
}

// Save implements scanning.Store: the row and scanning.EventChanged commit together.
func (s *Store) Save(ctx context.Context, c scanning.Config) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		err := s.q(ctx).SaveSettings(ctx, gen.SaveSettingsParams{
			Mode: string(c.Mode), Url: c.URL, MaxSize: c.MaxSize, OverLimit: string(c.OverLimit), Unreachable: string(c.Unreachable),
			ReleaseAfter: safecast.IntToInt32(int(c.ReleaseAfter / time.Second)), BackfillPerMinute: safecast.IntToInt32(c.BackfillPerMinute),
			UpdatedBy: c.UpdatedBy, UpdatedAt: c.UpdatedAt,
		})
		if err != nil {
			return err
		}
		payload, err := chat.Event{Type: scanning.EventChanged, Topic: chat.PublicChannels}.Payload()
		if err != nil {
			return fmt.Errorf("encode event: %w", err)
		}
		if err := s.events.Write(ctx, outbox.Live(chat.PublicChannels, scanning.EventChanged, payload)); err != nil {
			return fmt.Errorf("write event: %w", err)
		}
		return nil
	})
}
