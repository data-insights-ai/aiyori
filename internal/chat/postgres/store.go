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

// WithSecrets seals the anonymous polls' secrets under kek (SECRETS_KEK,
// module.Core.Secrets): only the api, which has it, takes a changeable
// anonymous vote or erases one.
func WithSecrets(kek envelope.KEK) Option {
	return func(s *Store) { s.voterKeys = schema.NewVoterKeys(kek) }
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

// Emit implements chat.Store.
func (s *Store) Emit(ctx context.Context, e chat.Event) error {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return errors.New("chat/postgres: Emit outside InTx")
	}
	var headers map[string]string
	if e.Positioned() {
		head, err := s.position(ctx, e)
		if err != nil {
			return err
		}
		e.Seq = head.Seq
		// Who does not look at the conversation is told by the relay.
		headers = changes.Headers(e, head)
	}
	if userID, ok := e.Personal(); ok {
		if err := s.personal(ctx, userID, e); err != nil {
			return err
		}
	}
	payload, err := e.Payload()
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	err = s.events.Write(ctx, outbox.Entry{Topic: outbox.Realtime, Key: e.Topic, Type: string(e.Type), Payload: payload, Headers: headers})
	if err != nil {
		return fmt.Errorf("write event: %w", err)
	}
	return nil
}

// Notify implements chat.Store: notify's outbox topic, delivered by the
// same relay.
func (s *Store) Notify(ctx context.Context, m notify.Message) error {
	return s.events.Notify(ctx, m)
}

// ptr stores the zero value as NULL.
func ptr[T comparable](v T) *T {
	var zero T
	if v == zero {
		return nil
	}
	return &v
}
