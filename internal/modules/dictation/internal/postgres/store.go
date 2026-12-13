// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package postgres stores the dictation module's settings in its PostgreSQL
// schema "dictation", through the queries sqlc generates into gen. Its event
// goes into rho-kit's outbox in the transaction of its change.
package postgres

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/dictation"
	"github.com/data-insights-ai/aiyori/internal/modules/dictation/internal/postgres/gen"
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
		panic("dictation/postgres: " + err.Error()) // only a wrong literal above
	}
	return sub
}

// Store implements dictation.Store.
type Store struct {
	pool   *pgxbackend.Pool
	events *outbox.Writer
}

// NewStore returns a store on pool that writes events through events.
func NewStore(pool *pgxbackend.Pool, events *outbox.Writer) *Store {
	return &Store{pool: pool, events: events}
}

var _ dictation.Store = (*Store)(nil)

// q is the queries on ctx's transaction, else on the pool.
func (s *Store) q(ctx context.Context) *gen.Queries { return gen.New(s.pool.Querier(ctx)) }

// Config implements dictation.Store.
func (s *Store) Config(ctx context.Context) (dictation.Config, error) {
	r, err := s.q(ctx).Settings(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return dictation.Config{}, dictation.ErrNotFound
	}
	if err != nil {
		return dictation.Config{}, err
	}
	return dictation.Config{
		Mode: dictation.Mode(r.Mode), BaseURL: r.BaseUrl, Model: r.Model, SealedKey: r.SealedKey,
		UpdatedBy: r.UpdatedBy, UpdatedAt: r.UpdatedAt,
	}, nil
}

// Save implements dictation.Store: the row and dictation.EventChanged commit together.
func (s *Store) Save(ctx context.Context, c dictation.Config) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		err := s.q(ctx).SaveSettings(ctx, gen.SaveSettingsParams{
			Mode: string(c.Mode), BaseUrl: c.BaseURL, Model: c.Model, SealedKey: c.SealedKey, UpdatedBy: c.UpdatedBy, UpdatedAt: c.UpdatedAt,
		})
		if err != nil {
			return err
		}
		payload, err := chat.Event{Type: dictation.EventChanged, Topic: chat.PublicChannels}.Payload()
		if err != nil {
			return fmt.Errorf("encode event: %w", err)
		}
		err = s.events.Write(ctx, outbox.Live(chat.PublicChannels, dictation.EventChanged, payload))
		if err != nil {
			return fmt.Errorf("write event: %w", err)
		}
		return nil
	})
}
