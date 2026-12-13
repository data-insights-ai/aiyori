// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package postgres stores the connectors module's data in its PostgreSQL
// schema "connectors", through the queries sqlc generates into gen.
package postgres

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/internal/postgres/gen"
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
		panic("connectors/postgres: " + err.Error()) // only a wrong literal above
	}
	return sub
}

// changes writes the events of one store's changes into rho-kit's
// outbox, in the change's transaction.
type changes struct {
	db     *pgxbackend.Pool
	events *outbox.Writer
}

// inTx runs fn in a transaction that also writes ev, once per its topic;
// inside a caller's transaction, in a savepoint of it.
func (c changes) inTx(ctx context.Context, ev connectors.Event, fn func(*gen.Queries) error) error {
	return c.removing(ctx, ev, func(q *gen.Queries) ([]uuid.UUID, error) { return nil, fn(q) })
}

// q is the queries on ctx's transaction, else on the pool.
func (c changes) q(ctx context.Context) *gen.Queries { return gen.New(c.db.Querier(ctx)) }

// removing is inTx for a change that removes connectors: fn returns
// their ids, and each gets Removed.
func (c changes) removing(ctx context.Context, ev connectors.Event, fn func(*gen.Queries) ([]uuid.UUID, error)) error {
	return c.db.InTx(ctx, func(ctx context.Context) error {
		removed, err := fn(c.q(ctx))
		if err != nil {
			return err
		}
		return c.write(ctx, ev, removed)
	})
}

// write puts ev in the outbox once per topic, its module event on
// identity.ServerTopic, and Removed once per
// removed connector on identity.ServerTopic, which only modules hear
// (module.Provides.Emits): no browser learns of another scope's
// connectors from it.
func (c changes) write(ctx context.Context, ev connectors.Event, removed []uuid.UUID) error {
	if c.events == nil {
		return nil
	}
	payload, err := ev.Payload()
	if err != nil {
		return fmt.Errorf("encode change: %w", err)
	}
	put := func(topic, kind string, payload []byte) error {
		return c.events.Write(ctx, outbox.Live(topic, kind, payload))
	}
	for _, topic := range ev.Topics {
		if err := put(topic, string(ev.Type), payload); err != nil {
			return fmt.Errorf("write change: %w", err)
		}
	}
	if ev.Module != nil {
		if err := put(identity.ServerTopic, ev.Module.Name, ev.Module.Payload); err != nil {
			return fmt.Errorf("write module event: %w", err)
		}
	}
	for _, id := range removed {
		gone, err := connectors.RemovedPayload(id)
		if err != nil {
			return fmt.Errorf("encode removal: %w", err)
		}
		if err := put(identity.ServerTopic, connectors.Removed, gone); err != nil {
			return fmt.Errorf("write removal: %w", err)
		}
	}
	return nil
}
