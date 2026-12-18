// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package postgres stores the emoji module's data in its PostgreSQL schema
// "emoji", through the queries sqlc generates into gen. Its event goes
// into rho-kit's outbox in the transaction of its change.
package postgres

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/redact"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

//go:embed rights.txt rights-work.txt
var rightsFiles embed.FS

// Rights holds what the api's and the work role's logins may do in the
// schema (module.Schema.Rights).
func Rights() fs.FS { return rightsFiles }

// Migrations returns the module's migrations for the migrate role.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		panic("emoji/postgres: " + err.Error()) // only a wrong literal above
	}
	return sub
}

// Store implements emoji.Store.
type Store struct {
	pool   *pgxbackend.Pool
	events *outbox.Writer
}

// NewStore returns a store on pool that writes events through events. The
// work role, which only reads, passes nil.
func NewStore(pool *pgxbackend.Pool, events *outbox.Writer) *Store {
	return &Store{pool: pool, events: events}
}

var _ emoji.Store = (*Store)(nil)

// q is the queries on ctx's transaction, else on the pool.
func (s *Store) q(ctx context.Context) *gen.Queries { return gen.New(s.pool.Querier(ctx)) }

// Insert implements emoji.Store; a taken name is chat.ErrConflict.
func (s *Store) Insert(ctx context.Context, e emoji.CustomEmoji, room func(total, byCreator int) error) error {
	return s.changing(ctx, func(q *gen.Queries) (bool, error) {
		if err := q.LockCustomEmojiInserts(ctx); err != nil {
			return false, err
		}
		n, err := q.CountCustomEmoji(ctx, e.CreatedBy)
		if err != nil {
			return false, err
		}
		if err := room(int(n.Total), int(n.ByCreator)); err != nil {
			return false, err
		}
		err = q.InsertCustomEmoji(ctx, gen.InsertCustomEmojiParams{
			ID: e.ID, Name: e.Name, ContentType: e.ContentType, Animated: e.Animated, CreatedBy: e.CreatedBy, CreatedAt: e.CreatedAt,
		})
		return err == nil, mapErr(err)
	})
}

// ByName implements emoji.Store.
func (s *Store) ByName(ctx context.Context, name string) (emoji.CustomEmoji, error) {
	e, err := s.q(ctx).CustomEmojiByName(ctx, name)
	if err != nil {
		return emoji.CustomEmoji{}, mapErr(err)
	}
	return toCustomEmoji(e), nil
}

// List implements emoji.Store.
func (s *Store) List(ctx context.Context) ([]emoji.CustomEmoji, error) {
	return customEmoji(s.q(ctx).CustomEmojiList(ctx))
}

// By implements emoji.Store.
func (s *Store) By(ctx context.Context, userID uuid.UUID) ([]emoji.CustomEmoji, error) {
	return customEmoji(s.q(ctx).CustomEmojiBy(ctx, userID))
}

// Delete implements emoji.Store.
func (s *Store) Delete(ctx context.Context, ids []uuid.UUID) (int, error) {
	var n int64
	err := s.changing(ctx, func(q *gen.Queries) (bool, error) {
		var err error
		n, err = q.DeleteCustomEmoji(ctx, ids)
		return n > 0, err
	})
	return int(n), err
}

// changing runs change in a transaction and, when it reports a change,
// writes EventChanged with it.
func (s *Store) changing(ctx context.Context, change func(*gen.Queries) (bool, error)) error {
	if s.events == nil {
		return redact.Safe("emoji/postgres: a store without an outbox only reads")
	}
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		changed, err := change(s.q(ctx))
		if err != nil || !changed {
			return err
		}
		payload, err := chat.Event{Type: emoji.EventChanged, Topic: chat.PublicChannels}.Payload()
		if err != nil {
			return fmt.Errorf("encode event: %w", err)
		}
		err = s.events.Write(ctx, outbox.Live(chat.PublicChannels, string(emoji.EventChanged), payload))
		if err != nil {
			return fmt.Errorf("write event: %w", err)
		}
		return nil
	})
}

// mapErr turns "no rows" into chat.ErrNotFound and a taken name into
// chat.ErrConflict; the text names the field, never the value.
func mapErr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return chat.ErrNotFound
	}
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == "23505" && pg.ConstraintName == "custom_emoji_name" {
		return fmt.Errorf("%w: name: taken", chat.ErrConflict)
	}
	return err
}

func customEmoji(rows []gen.EmojiCustomEmoji, err error) ([]emoji.CustomEmoji, error) {
	if err != nil {
		return nil, err
	}
	out := make([]emoji.CustomEmoji, len(rows))
	for i, e := range rows {
		out[i] = toCustomEmoji(e)
	}
	return out, nil
}

func toCustomEmoji(e gen.EmojiCustomEmoji) emoji.CustomEmoji {
	return emoji.CustomEmoji{ID: e.ID, Name: e.Name, ContentType: e.ContentType, Animated: e.Animated, CreatedBy: e.CreatedBy, CreatedAt: e.CreatedAt}
}
