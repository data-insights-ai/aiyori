// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"fmt"
	"log/slog"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// Option changes the skills' or the billing store.
type Option func(*changes)

// WithOutbox writes a store's changes (assistant.Event) through events,
// in the transaction of the change. A store without it, the work role's, which changes no skill or key,
// writes none.
func WithOutbox(events *outbox.Writer) Option {
	return func(c *changes) { c.events = events }
}

// WithAdmins names the admins, who hear of what only they manage: the
// usage of every run (Store.FinishRun). A lookup that fails is logged on
// log and the run is recorded without its event: the record never
// depends on a notification.
func WithAdmins(a Admins, log *slog.Logger) Option {
	return func(c *changes) { c.admins, c.log = a, log }
}

// Admins lists the enabled admins; identity.Service answers it.
type Admins interface {
	AdminIDs(ctx context.Context) ([]uuid.UUID, error)
}

// changes writes the changes of one store.
type changes struct {
	db     *pgxbackend.Pool
	events *outbox.Writer
	admins Admins
	log    *slog.Logger
}

func newChanges(db *pgxbackend.Pool, opts []Option) changes {
	c := changes{db: db}
	for _, opt := range opts {
		opt(&c)
	}
	return c
}

// inTx runs fn in a transaction that also writes ch, once per topic;
// inside a caller's transaction, in a savepoint of it.
func (c changes) inTx(ctx context.Context, ch assistant.Event, fn func(*gen.Queries) error) error {
	return c.inTxAll(ctx, []assistant.Event{ch}, fn)
}

// inTxAll runs fn in a transaction that also writes each of evs,
// once per its topic.
func (c changes) inTxAll(ctx context.Context, evs []assistant.Event, fn func(*gen.Queries) error) error {
	return c.inTxOf(ctx, func(q *gen.Queries) ([]assistant.Event, error) { return evs, fn(q) })
}

// inTxOf is inTxAll for a change whose events fn finds as it runs (what
// it deleted, say), written in its transaction.
func (c changes) inTxOf(ctx context.Context, fn func(*gen.Queries) ([]assistant.Event, error)) error {
	return c.inTxTold(ctx, func(q *gen.Queries) ([]assistant.Event, []notify.Message, error) {
		evs, err := fn(q)
		return evs, nil, err
	})
}

// inTxTold is inTxOf for a change that also asks notify for something
// (outbox.Notify): fn's messages go into the outbox in its transaction.
func (c changes) inTxTold(ctx context.Context, fn func(*gen.Queries) ([]assistant.Event, []notify.Message, error)) error {
	return c.db.InTx(ctx, func(ctx context.Context) error {
		evs, told, err := fn(c.q(ctx))
		if err != nil {
			return err
		}
		if c.events == nil {
			return nil
		}
		if err := c.tell(ctx, told); err != nil {
			return err
		}
		for _, ch := range evs {
			if err := c.write(ctx, ch); err != nil {
				return err
			}
		}
		return nil
	})
}

// write puts ch in the outbox once per topic.
func (c changes) write(ctx context.Context, ch assistant.Event) error {
	if len(ch.Topics) == 0 {
		return nil
	}
	payload, err := ch.Payload()
	if err != nil {
		return fmt.Errorf("encode change: %w", err)
	}
	for _, topic := range ch.Topics {
		err := c.events.Write(ctx, outbox.Live(topic, string(ch.Type), payload))
		if err != nil {
			return fmt.Errorf("write change: %w", err)
		}
	}
	return nil
}

// tell puts each of msgs in the outbox for notify.
func (c changes) tell(ctx context.Context, msgs []notify.Message) error {
	for _, m := range msgs {
		if err := c.events.Notify(ctx, m); err != nil {
			return fmt.Errorf("ask notify: %w", err)
		}
	}
	return nil
}
