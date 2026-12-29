// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package postgres stores the chat module's data in its PostgreSQL schema
// "chat", through the queries sqlc generates into gen.
package postgres

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"time"

	"github.com/bds421/rho-kit/crypto/v2/envelope"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/changes"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
	pgrecords "github.com/data-insights-ai/aiyori/internal/chat/postgres/records"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/schema"
	pgsearch "github.com/data-insights-ai/aiyori/internal/chat/postgres/search"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/onetrip"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Migrations returns the module's migrations for the migrate role.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		panic("chat/postgres: " + err.Error()) // only a wrong literal above
	}
	return sub
}

// Store implements chat.Store. Events go into rho-kit's outbox in the same
// transaction, so a rolled-back change sends nothing. The search and the
// records are sub-packages it embeds.
type Store struct {
	*searchStore
	*recordsStore
	pool          *pgxbackend.Pool
	events        *outbox.Writer
	answers       AnswerQueue
	searchTimeout time.Duration
	voterKeys     schema.VoterKeys
	ballotKeys    schema.BallotKeys
}

// The sub-packages' stores under names of their own, so Store embeds
// both.
type (
	searchStore  = pgsearch.Store
	recordsStore = pgrecords.Store
)

// DefaultSearchTimeout is how long a search may run unless
// WithSearchTimeout says otherwise.
const DefaultSearchTimeout = 5 * time.Second

// WithSearchTimeout bounds how long one search runs in the database
// (statement_timeout); a longer one fails instead of holding a connection.
func WithSearchTimeout(d time.Duration) Option { return func(s *Store) { s.searchTimeout = d } }

// WithSecrets seals the anonymous polls' secrets and signing keys under
// kek (SECRETS_KEK, module.Core.Secrets): only the api, which has it,
// takes a changeable anonymous vote or erases one, and signs a ballot
// token.
func WithSecrets(kek envelope.KEK) Option {
	return func(s *Store) { s.voterKeys, s.ballotKeys = schema.NewVoterKeys(kek), schema.NewBallotKeys(kek) }
}

// Option changes a Store.
type Option func(*Store)

// NewStore returns a store on pool that writes events through events.
func NewStore(pool *pgxbackend.Pool, events *outbox.Writer, opts ...Option) *Store {
	s := &Store{pool: pool, events: events, answers: noAnswers{}, searchTimeout: DefaultSearchTimeout}
	for _, opt := range opts {
		opt(s)
	}
	s.searchStore, s.recordsStore = pgsearch.New(pool, s.searchTimeout), pgrecords.New(pool, s.voterKeys)
	return s
}

// InTx implements chat.Store: fn runs in a transaction carried by its ctx,
// or in a savepoint of the caller's (rho-kit's Pool.InTx).
func (s *Store) InTx(ctx context.Context, fn func(context.Context, chat.Store) error) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error { return fn(ctx, s) })
}

// q is the queries on ctx's transaction, else on the pool.
func (s *Store) q(ctx context.Context) *gen.Queries { return gen.New(s.pool.Querier(ctx)) }

// Emit implements chat.Store. Of members that left together, only the last
// event tells who does not look at the conversation how its head stands.
func (s *Store) Emit(ctx context.Context, events ...chat.Event) error {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return errors.New("chat/postgres: Emit outside InTx")
	}
	events = slices.Clone(events)
	entries := make([]outbox.Entry, len(events))
	for i := 0; i < len(events); {
		n := 1
		if events[i].Positioned() {
			n = together(events[i:])
			head, err := s.position(ctx, events[i:i+n])
			if err != nil {
				return err
			}
			for k := range n {
				events[i+k].Seq = head.Seq - int64(n-1-k)
			}
			// Who does not look at the conversation is told by the relay.
			entries[i+n-1].Headers = changes.Headers(events[i+n-1], head)
		}
		i += n
	}
	if err := s.personal(ctx, events); err != nil {
		return err
	}
	for i, e := range events {
		payload, err := e.Payload()
		if err != nil {
			return fmt.Errorf("encode event: %w", err)
		}
		entries[i] = outbox.Entry{Topic: outbox.Realtime, Key: e.Topic, Type: string(e.Type), Payload: payload, Headers: entries[i].Headers}
	}
	if err := s.events.Write(ctx, entries...); err != nil {
		return fmt.Errorf("write events: %w", err)
	}
	return nil
}

// Notify implements chat.Store: notify's outbox topic, delivered by the
// same relay.
func (s *Store) Notify(ctx context.Context, messages ...notify.Message) error {
	requests := make([]outbox.Request, len(messages))
	for i, m := range messages {
		requests[i] = m
	}
	return s.events.Notify(ctx, requests...)
}

// inOneTrip runs the writes 0 to n-1 on ctx's transaction, many of them in
// one trip to the database (onetrip).
func inOneTrip(ctx context.Context, n int, write func(ctx context.Context, i int) error) error {
	all := func(ctx context.Context) error {
		for i := range n {
			if err := write(ctx, i); err != nil {
				return err
			}
		}
		return nil
	}
	if n <= 1 {
		return all(ctx)
	}
	return onetrip.Do(ctx, all)
}

// ptr stores the zero value as NULL.
func ptr[T comparable](v T) *T {
	var zero T
	if v == zero {
		return nil
	}
	return &v
}
