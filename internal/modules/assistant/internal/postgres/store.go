// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package postgres stores the assistant module's data in its PostgreSQL
// schema "assistant", through the queries sqlc generates into gen.
package postgres

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres/gen"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Migrations returns the module's migrations for the migrate role.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		panic("assistant/postgres: " + err.Error()) // only a wrong literal above
	}
	return sub
}

//go:embed rights.txt rights-work.txt
var rightsFiles embed.FS

// Rights holds what the api's login (rights.txt) and the work role's
// (rights-work.txt) may do in the schema, their part of
// internal/app/migrations' lists (module.Schema.Rights).
func Rights() fs.FS { return rightsFiles }

// Store implements assistant.Store.
type Store struct {
	db      *pgxbackend.Pool
	changes changes
}

// NewStore returns a store on db. With WithOutbox it tells everyone signed in that an
// assistant's settings changed (assistant.AssistantsChanged), and with
// WithAdmins too the admins and the person who asked that a run's usage
// counts (assistant.UsageChanged).
func NewStore(db *pgxbackend.Pool, opts ...Option) *Store {
	return &Store{db: db, changes: newChanges(db, opts)}
}

// assistantsChanged is assistants.changed of one assistant, for everyone
// signed in, who list the assistants.
func assistantsChanged(id uuid.UUID) assistant.Event {
	return assistant.Event{Type: assistant.AssistantsChanged, ID: id, Topics: []string{chat.PublicChannels}}
}

// InsertSettings implements assistant.Store.
func (s *Store) InsertSettings(ctx context.Context, in assistant.Settings) error {
	return s.changes.inTx(ctx, assistantsChanged(in.AssistantID), func(q *gen.Queries) error {
		return q.InsertSettings(ctx, gen.InsertSettingsParams{
			UserID: in.AssistantID, Provider: in.Provider, Model: in.Model, Instructions: in.Instructions,
			UpdatedAt: in.UpdatedAt, Browser: in.Browser, Workspace: in.Workspace, Web: in.Web,
			Connectors: limitColumn(in.Connectors),
		})
	})
}

// limitColumn is a ConnectorLimit as the column keeps it: NULL for none,
// else the list, empty when it allows no connector.
func limitColumn(l assistant.ConnectorLimit) []uuid.UUID {
	if !l.Limited {
		return nil
	}
	if l.Connectors == nil {
		return []uuid.UUID{}
	}
	return l.Connectors
}

// SetConnectorLimit implements assistant.Store.
func (s *Store) SetConnectorLimit(ctx context.Context, assistantID uuid.UUID, l assistant.ConnectorLimit) error {
	return s.changes.inTx(ctx, assistantsChanged(assistantID), func(q *gen.Queries) error {
		return q.SetConnectorLimit(ctx, gen.SetConnectorLimitParams{UserID: assistantID, Connectors: limitColumn(l)})
	})
}

// DeleteSettings implements assistant.Store.
func (s *Store) DeleteSettings(ctx context.Context, assistantID uuid.UUID) error {
	return s.q(ctx).DeleteSettings(ctx, assistantID)
}

// Settings implements assistant.Store.
func (s *Store) Settings(ctx context.Context, assistantID uuid.UUID) (assistant.Settings, error) {
	row, err := s.q(ctx).Settings(ctx, assistantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return assistant.Settings{}, assistant.ErrNotFound
	}
	return toSettings(gen.AllSettingsRow(row)), err
}

// AllSettings implements assistant.Store.
func (s *Store) AllSettings(ctx context.Context) (map[uuid.UUID]assistant.Settings, error) {
	rows, err := s.q(ctx).AllSettings(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]assistant.Settings, len(rows))
	for _, row := range rows {
		out[row.UserID] = toSettings(row)
	}
	return out, nil
}

// UpdateSettings implements assistant.Store.
func (s *Store) UpdateSettings(ctx context.Context, in assistant.Settings) error {
	return s.changes.inTx(ctx, assistantsChanged(in.AssistantID), func(q *gen.Queries) error {
		rows, err := q.UpdateSettings(ctx, gen.UpdateSettingsParams{
			UserID: in.AssistantID, Provider: in.Provider, Model: in.Model, Instructions: in.Instructions,
			UpdatedAt: in.UpdatedAt, Browser: in.Browser, Workspace: in.Workspace, Web: in.Web,
			Version: int64(in.Version),
		})
		if err == nil && rows == 0 {
			return assistant.ErrConflict
		}
		return err
	})
}

func toSettings(row gen.AllSettingsRow) assistant.Settings {
	return assistant.Settings{
		AssistantID: row.UserID, Provider: row.Provider, Model: row.Model, Instructions: row.Instructions, UpdatedAt: row.UpdatedAt, Version: int(row.Version),
		Default: row.IsDefault, Browser: row.Browser, Workspace: row.Workspace, Web: row.Web,
		Connectors: assistant.ConnectorLimit{Limited: row.Connectors != nil, Connectors: row.Connectors},
	}
}

// SetDefault implements assistant.Store: the owner's default before and
// any mark of the assistant go, in one transaction with the new mark.
func (s *Store) SetDefault(ctx context.Context, assistantID uuid.UUID, owner *uuid.UUID, isDefault bool) error {
	if s.changes.db == nil {
		return errors.New("assistant/postgres: SetDefault needs a pool or a connection")
	}
	return s.changes.inTx(ctx, assistantsChanged(assistantID), func(q *gen.Queries) error {
		if err := q.ClearDefault(ctx, assistantID); err != nil || !isDefault {
			return err
		}
		if err := q.ClearOwnerDefault(ctx, owner); err != nil {
			return err
		}
		return q.InsertDefault(ctx, gen.InsertDefaultParams{AssistantID: assistantID, OwnerID: owner})
	})
}

// nonNil is list, or an empty list for nil: the text[] columns are NOT NULL.
func nonNil(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}
