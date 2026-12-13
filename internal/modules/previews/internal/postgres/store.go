// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package postgres stores the previews module's data in its PostgreSQL
// schema "previews", through the queries sqlc generates into gen. Events
// go into rho-kit's outbox in the transaction of their change.
package postgres

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/previews"
	"github.com/data-insights-ai/aiyori/internal/modules/previews/internal/postgres/gen"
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
		panic("previews/postgres: " + err.Error()) // only a wrong literal above
	}
	return sub
}

// Store implements previews.Store.
type Store struct {
	pool   *pgxbackend.Pool
	events *outbox.Writer
}

// NewStore returns a store on pool that writes events through events.
func NewStore(pool *pgxbackend.Pool, events *outbox.Writer) *Store {
	return &Store{pool: pool, events: events}
}

var _ previews.Store = (*Store)(nil)

// InTx implements previews.Store: fn runs in a transaction carried by its ctx,
// or in a savepoint of the caller's (rho-kit's Pool.InTx).
func (s *Store) InTx(ctx context.Context, fn func(context.Context, previews.Store) error) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error { return fn(ctx, s) })
}

// q is the queries on ctx's transaction, else on the pool.
func (s *Store) q(ctx context.Context) *gen.Queries { return gen.New(s.pool.Querier(ctx)) }

// Emit implements previews.Store, as chat writes its events.
func (s *Store) Emit(ctx context.Context, e chat.Event) error {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return errors.New("previews/postgres: Emit outside InTx")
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

// Lock implements previews.Store.
func (s *Store) Lock(ctx context.Context, messageID uuid.UUID) error {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return errors.New("previews/postgres: Lock outside InTx")
	}
	return s.q(ctx).LockMessage(ctx, "previews:"+messageID.String())
}

// Replace implements previews.Store: a link the message had keeps its
// row, at its new position; the others are new and due at once. It runs
// in a transaction of its own, or in a savepoint of the caller's.
func (s *Store) Replace(ctx context.Context, m previews.Message, links []string, at time.Time, fetch bool) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error { return s.replace(ctx, s.q(ctx), m, links, at, fetch) })
}

func (s *Store) replace(ctx context.Context, q *gen.Queries, m previews.Message, links []string, at time.Time, fetch bool) error {
	old, err := q.LinksOfMessage(ctx, m.ID)
	if err != nil {
		return err
	}
	if err := q.DeleteLinks(ctx, m.ID); err != nil {
		return err
	}
	for i, link := range links {
		row := gen.InsertLinkParams{
			MessageID: m.ID, Position: int16(i), ChannelID: m.ChannelID, ThreadRootID: threadRoot(m.ThreadRootID),
			Url: link, State: string(previews.Pending), NextAttemptAt: &at, CreatedAt: at,
		}
		if !fetch {
			row.State, row.NextAttemptAt = string(previews.Failed), nil
		}
		if k := slices.IndexFunc(old, func(p gen.PreviewsLink) bool { return p.Url == link }); k >= 0 {
			p := old[k]
			row.State, row.Title, row.Description, row.SiteName, row.Attempts, row.NextAttemptAt, row.CreatedAt =
				p.State, p.Title, p.Description, p.SiteName, p.Attempts, p.NextAttemptAt, p.CreatedAt
		}
		if err := q.InsertLink(ctx, row); err != nil {
			return gone(err)
		}
	}
	return nil
}

// gone maps a foreign key violation, a message retention or a deletion
// took meanwhile, to previews.ErrGone.
func gone(err error) error {
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "23503" {
		return fmt.Errorf("%w: %w", previews.ErrGone, err)
	}
	return err
}

// threadRoot is a reply's root, NULL for a message in the channel.
func threadRoot(id uuid.UUID) *uuid.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	return &id
}

// Claim implements previews.Store.
func (s *Store) Claim(ctx context.Context, now, leaseUntil time.Time, busy []uuid.UUID) (previews.Due, bool, error) {
	if busy == nil {
		busy = []uuid.UUID{} // sent as an empty array, never NULL
	}
	r, err := s.q(ctx).ClaimLink(ctx, gen.ClaimLinkParams{Now: &now, LeaseUntil: &leaseUntil, Busy: busy})
	if errors.Is(err, pgx.ErrNoRows) {
		return previews.Due{}, false, nil
	}
	if err != nil {
		return previews.Due{}, false, err
	}
	d := previews.Due{
		MessageID: r.MessageID, ChannelID: r.ChannelID, Position: int(r.Position), URL: r.Url, Attempts: int(r.Attempts), Lease: leaseUntil,
	}
	if r.ThreadRootID != nil {
		d.ThreadRootID = *r.ThreadRootID
	}
	return d, true, nil
}

// Finish implements previews.Store.
func (s *Store) Finish(ctx context.Context, d previews.Due, state previews.State, preview chat.LinkPreview, next *time.Time) (bool, error) {
	n, err := s.q(ctx).FinishLink(ctx, gen.FinishLinkParams{
		MessageID: d.MessageID, Position: safecast.IntToInt16(d.Position), State: string(state),
		Title: preview.Title, Description: preview.Description, SiteName: preview.SiteName, NextAttemptAt: next, Lease: &d.Lease,
	})
	return n > 0, err
}

// Remove implements previews.Store.
func (s *Store) Remove(ctx context.Context, messageID uuid.UUID, position int) (bool, error) {
	n, err := s.q(ctx).RemoveLink(ctx, gen.RemoveLinkParams{MessageID: messageID, Position: safecast.IntToInt16(position)})
	return n > 0, err
}

// Of implements previews.Store.
func (s *Store) Of(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]chat.LinkPreview, error) {
	rows, err := s.q(ctx).ReadyLinks(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID][]chat.LinkPreview{}
	for _, r := range rows {
		out[r.MessageID] = append(out[r.MessageID], chat.LinkPreview{
			Position: int(r.Position), URL: r.Url, Title: r.Title, Description: r.Description, SiteName: r.SiteName,
		})
	}
	return out, nil
}
