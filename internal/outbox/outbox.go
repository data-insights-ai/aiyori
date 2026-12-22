// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package outbox writes what a change tells others into rho-kit's outbox,
// in the change's own transaction, so a rolled-back change tells nobody.
// The api's relay reads the entries back and sends them on by topic: a
// realtime event to the browsers (Realtime), a notification request to
// notify (Notify). Cores and modules alike write through one Writer, which
// the roles build (internal/app) and hand them.
package outbox

import (
	"context"
	"fmt"
	"slices"
	"uuid"

	kitoutbox "github.com/bds421/rho-kit/infra/outbox/postgres/v2"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/infra/v2/outbox"

	"github.com/data-insights-ai/aiyori/internal/onetrip"
)

// The topics the relay routes by.
const (
	// Realtime is a browser event; its key is the realtime topic it goes
	// to (a conversation's, a person's).
	Realtime = "realtime"
	// Notify is what a producer asks notify for; its key is the
	// conversation or person whose requests go out in order.
	Notify = "notify"
)

// Schema holds rho-kit's outbox tables (kitoutbox.WithSchema).
const Schema = "outbox"

// Table is the outbox on pool, which a Writer writes into and the relay
// reads; opts add to its schema.
func Table(pool *pgxbackend.Pool, opts ...kitoutbox.Option) *kitoutbox.Store {
	return kitoutbox.NewWithOptions(pool.Pool(), append([]kitoutbox.Option{kitoutbox.WithSchema(Schema)}, opts...)...)
}

// Entry is one thing to tell: its topic, its key (the order the relay
// keeps, PublishKey), its type and payload, and headers only the relay
// reads.
type Entry struct {
	Topic   string
	Key     string
	Type    string
	Payload []byte
	Headers map[string]string
}

// Live is a realtime event of kind on the realtime topic key.
func Live(key, kind string, payload []byte) Entry {
	return Entry{Topic: Realtime, Key: key, Type: kind, Payload: payload}
}

// Request is what a producer asks notify for (notify.Message).
type Request interface {
	Key() string
	Type() string
	Payload() ([]byte, error)
}

// Notification is the entry of r on the Notify topic.
func Notification(r Request) (Entry, error) {
	payload, err := r.Payload()
	if err != nil {
		return Entry{}, fmt.Errorf("encode %s: %w", r.Type(), err)
	}
	return Entry{Topic: Notify, Key: r.Key(), Type: r.Type(), Payload: payload}, nil
}

// Writer writes entries in the transaction of their change, and only
// there, so nobody hears of a change that rolls back; it wakes the relay
// once they commit, so they go out at once. A write whose change the
// database does not hold takes a transaction of its own.
type Writer struct {
	inTx *outbox.Writer
	wake func()
}

// NewWriter writes into store; wake tells the relay of a commit (in the
// work role, whose commits wake it through PostgreSQL, nil).
func NewWriter(store outbox.Inserter, wake func()) *Writer {
	if wake == nil {
		wake = func() {}
	}
	return &Writer{inTx: outbox.NewWriter(store, kitoutbox.RequireTx), wake: wake}
}

// Write writes entries, in their order, in the transaction ctx carries; it
// fails outside one. Many go in one trip to the database: rho-kit's outbox
// has no insert of many entries (infra/outbox, Inserter), so each is still
// a statement of its own.
func (w *Writer) Write(ctx context.Context, entries ...Entry) error {
	write := func(ctx context.Context) error {
		for _, e := range entries {
			if err := w.inTx.Write(ctx, e.params()); err != nil {
				return fmt.Errorf("write %s: %w", e.Type, err)
			}
		}
		return nil
	}
	var err error
	if len(entries) > 1 {
		err = onetrip.Do(ctx, write)
	} else {
		err = write(ctx)
	}
	if err != nil || len(entries) == 0 {
		return err
	}
	pgxbackend.AfterEnd(ctx, func(_ context.Context, committed bool) error {
		if committed {
			w.wake()
		}
		return nil
	})
	return nil
}

func (e Entry) params() outbox.WriteParams {
	return outbox.WriteParams{
		Topic: e.Topic, RoutingKey: e.Key, MessageID: uuid.NewV7().String(), MessageType: e.Type,
		Payload: e.Payload, Headers: e.Headers,
	}
}

// PublishKey is the order the relay keeps: an entry's key, so entries of
// one key go out in their order and those of different keys at once. An
// entry on one of the unordered keys is a key of its own: it carries no
// state, only that browsers refetch, so its order does not matter, and
// many of them on one key would take one slot of the relay's in turn.
func PublishKey(unordered ...string) func(outbox.Entry) string {
	return func(e outbox.Entry) string {
		if slices.Contains(unordered, e.RoutingKey) {
			return e.ID.String()
		}
		return e.RoutingKey
	}
}

// Notify writes requests on the Notify topic in the transaction ctx
// carries, as every store's Notify does; it fails outside one.
func (w *Writer) Notify(ctx context.Context, requests ...Request) error {
	entries := make([]Entry, len(requests))
	for i, r := range requests {
		var err error
		if entries[i], err = Notification(r); err != nil {
			return err
		}
	}
	return w.Write(ctx, entries...)
}
