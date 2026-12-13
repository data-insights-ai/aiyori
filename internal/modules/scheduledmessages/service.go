// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package scheduledmessages keeps the messages a person set to send at a
// set time and sends them in its round, through the chat service as the
// person, with chat's checks at the time of sending. Its summary counts
// what the person set aside for later, asking the drafts and reminders
// modules for theirs. It reads no other module's tables (README.md).
package scheduledmessages

import (
	"context"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// ModuleName is the module's name, which the modules that need it name.
const ModuleName = "scheduledmessages"

// Bounds of what one person keeps; they protect the database from a
// runaway script, not people from planning.
const (
	// MaxScheduled is how many messages one person may have scheduled or
	// failed at once.
	MaxScheduled = 100
	// MaxAhead is how far ahead a message may be set.
	MaxAhead = 366 * 24 * time.Hour
)

// Defaults of the round (WithLease, WithBatch; the wire reads the interval).
const (
	// DefaultInterval is how often the round looks for due messages unless
	// SCHEDULED_MESSAGES_INTERVAL says otherwise: a message goes out at most this late.
	DefaultInterval = 15 * time.Second
	// DefaultLease is how long a claimed message stays with the instance
	// that claimed it. After it, another instance retries the send; the
	// message keeps its id, so it is posted once (chat.NewMessage.ID).
	DefaultLease = time.Minute
	// DefaultBatch is how many due messages one round sends before it looks again.
	DefaultBatch = 50
)

// Service is what the scheduled messages module does. Every method but
// the round's acts for the caller in the context (identity.PrincipalFrom).
type Service struct {
	store    Store
	chat     Chat
	uploads  Uploads
	accounts Accounts
	audit    Audit
	now      func() time.Time
	lease    time.Duration
	batch    int
}

// Option changes how a Service is built; tests use them.
type Option func(*Service)

// WithClock makes the service read the time from now.
func WithClock(now func() time.Time) Option { return func(s *Service) { s.now = now } }

// WithAudit records what the module does in a; without it nothing is
// recorded, as in tests that do not ask.
func WithAudit(a Audit) Option { return func(s *Service) { s.audit = a } }

// WithLease sets how long a claimed message stays claimed (DefaultLease).
func WithLease(d time.Duration) Option { return func(s *Service) { s.lease = d } }

// WithBatch sets how many due items a round claims (DefaultBatch).
func WithBatch(n int) Option { return func(s *Service) { s.batch = n } }

// NewService builds the service. chats posts and checks access; uploads
// keeps a scheduled message's files; accounts tells whether an author is
// still enabled.
func NewService(store Store, chats Chat, uploads Uploads, accounts Accounts, opts ...Option) *Service {
	s := &Service{store: store, chat: chats, uploads: uploads, accounts: accounts, now: time.Now, lease: DefaultLease, batch: DefaultBatch, audit: noAudit{}}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// Reach answers ErrNotFound for an item outside the channels of a key
// limited to some, as chat does for their contents (ADR 0009).
func Reach(p identity.Principal, channelID uuid.UUID) error {
	if !p.Reaches(channelID) {
		return ErrNotFound
	}
	return nil
}

// Caller is the person a method acts for.
func Caller(ctx context.Context) (identity.Principal, error) {
	return identity.PrincipalFrom(ctx)
}

// Poster is the caller, who must be allowed to post: a scheduled message
// is a post made later.
func Poster(ctx context.Context) (identity.Principal, error) {
	p, err := Caller(ctx)
	if err != nil {
		return identity.Principal{}, err
	}
	if !p.Allows(identity.ScopeChatWrite) {
		return identity.Principal{}, fmt.Errorf("%w: the API key needs the scope %s", ErrForbidden, identity.ScopeChatWrite)
	}
	return p, nil
}

// InTx runs fn in a transaction and writes the events it adds in the same
// transaction, so a change and its realtime events commit together.
func (s *Service) InTx(ctx context.Context, fn func(ctx context.Context, tx Store, events *Emitter) error) error {
	return s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		events := &Emitter{tx: tx}
		if err := fn(ctx, tx, events); err != nil {
			return err
		}
		return events.flush(ctx)
	})
}

// When checks a time to send or remind at: after now, at most MaxAhead.
func (s *Service) When(field string, at time.Time) error {
	now := s.now()
	if !at.After(now) || at.After(now.Add(MaxAhead)) {
		return fmt.Errorf("%w: %s: a time after now and within a year", ErrInvalidInput, field)
	}
	return nil
}

// Page is a page of a person's scheduled messages and the cursor of the
// next.
type Page = module.KeyPage[Scheduled]

// listPage reads the caller's page of the list named list after the
// cursor (empty for the first) with read, ordered by key.
func listPage[T any](ctx context.Context, list, cursor string, limit int,
	read func(context.Context, module.Listing) ([]T, error), key func(T) module.Key,
) (module.KeyPage[T], error) {
	l, limit, err := module.ListingOf(ctx, list, cursor, limit, ErrInvalidInput)
	if err != nil {
		return module.KeyPage[T]{}, err
	}
	items, err := read(ctx, l)
	if err != nil {
		return module.KeyPage[T]{}, err
	}
	return module.KeyPageOf(list, items, limit, key), nil
}

// noAudit records nothing.
type noAudit struct{}

func (noAudit) Record(context.Context, audit.Entry) {}
