// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package postgres stores the holds module's data in its PostgreSQL
// schema "holds", through the queries sqlc generates into gen: the holds
// (Store) and their exports (Exports). Events go into rho-kit's outbox and
// an export's job onto River in the transaction of its change.
package postgres

import (
	"context"
	"embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/redact"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/holds"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

//go:embed rights.txt rights-work.txt
var rightsFiles embed.FS

// Rights holds what the logins may do in the schema, their part of
// internal/app/migrations/rights*.txt (module.Schema.Rights).
func Rights() fs.FS { return rightsFiles }

// Migrations returns the module's migrations for the migrate role.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		panic("holds/postgres: " + err.Error()) // only a wrong literal above
	}
	return sub
}

// Queue inserts the job that writes an export in a transaction.
type Queue interface {
	EnqueueTx(ctx context.Context, tx pgx.Tx, exportID uuid.UUID) error
}

// base is what Store and Exports share: the pool, the outbox and the
// queue.
type base struct {
	pool   *pgxbackend.Pool
	events *outbox.Writer
	queue  Queue
}

func newBase(pool *pgxbackend.Pool, events *outbox.Writer, queue Queue) base {
	return base{pool: pool, events: events, queue: queue} // the work role's store only reads the holds: events nil
}

// inTx runs fn in a transaction carried by its ctx, or in a savepoint of
// the caller's (rho-kit's Pool.InTx).
func (b base) inTx(ctx context.Context, fn func(context.Context) error) error {
	return b.pool.InTx(ctx, fn)
}

// q is the queries on ctx's transaction, else on the pool.
func (b base) q(ctx context.Context) *gen.Queries { return gen.New(b.pool.Querier(ctx)) }

// changed writes hold.updated on each recipient's own topic, with the
// hold's id only.
func (b base) changed(ctx context.Context, holdID uuid.UUID, to []uuid.UUID) error {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return redact.Safe("holds/postgres: Changed outside InTx")
	}
	if b.events == nil {
		return redact.Safe("holds/postgres: Changed on a store without an outbox")
	}
	payload, err := json.Marshal(struct {
		Type   string    `json:"type"`
		HoldID uuid.UUID `json:"holdId"`
	}{holds.EventUpdated, holdID})
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	for _, id := range to {
		err := b.events.Write(ctx, outbox.Live(chat.UserTopic(id), holds.EventUpdated, payload))
		if err != nil {
			return fmt.Errorf("write event: %w", err)
		}
	}
	return nil
}

// hold reads one hold with its custodians and channels.
func (b base) hold(ctx context.Context, id uuid.UUID, lock bool) (holds.Hold, error) {
	read := b.q(ctx).Hold
	if lock {
		read = b.q(ctx).HoldForUpdate
	}
	row, err := read(ctx, id)
	if err != nil {
		return holds.Hold{}, mapErr(err)
	}
	out, err := b.complete(ctx, []gen.HoldsHold{row})
	if err != nil {
		return holds.Hold{}, err
	}
	return out[0], nil
}

// complete reads the custodians and channels of rows.
func (b base) complete(ctx context.Context, rows []gen.HoldsHold) ([]holds.Hold, error) {
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	custodians, err := b.q(ctx).CustodiansOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	channels, err := b.q(ctx).ChannelsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]holds.Hold, len(rows))
	for i, r := range rows {
		out[i] = toHold(r)
		for _, c := range custodians {
			if c.HoldID == r.ID {
				out[i].Custodians = append(out[i].Custodians, holds.Custodian{PersonID: c.PersonID, Name: c.Name, Email: c.Email})
			}
		}
		out[i].Channels = []uuid.UUID{}
		for _, c := range channels {
			if c.HoldID == r.ID {
				out[i].Channels = append(out[i].Channels, c.ChannelID)
			}
		}
	}
	return out, nil
}

func toHold(r gen.HoldsHold) holds.Hold {
	return holds.Hold{
		ID: r.ID, Matter: r.Matter, Description: r.Description,
		From: maybe.Value(r.FromAt), To: maybe.Value(r.ToAt), CreatedBy: maybe.Value(r.CreatedBy),
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, ReleasedBy: maybe.Value(r.ReleasedBy), ReleasedAt: maybe.Value(r.ReleasedAt), Version: int(r.Version),
		Custodians: []holds.Custodian{},
	}
}

func mapErr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return holds.ErrNotFound
	}
	return err
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func idPtr(id uuid.UUID) *uuid.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	return &id
}

// txOf is ctx's transaction, which River's InsertTx takes; nil outside
// one, which River refuses.
func txOf(ctx context.Context) pgx.Tx {
	tx, _ := pgxbackend.TxFromContext(ctx)
	return tx
}
