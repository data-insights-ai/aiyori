// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package tasks is what an assistant does later: a follow-up it set
// itself, a recurring task of its owner's and the long job of a connector
// it follows, with their list for the person and the assistant's manager
// and the round that wakes the assistant when one is due. It is part of
// the assistant module (docs/explanation/assistants.md) on its schema's
// table assistant.tasks.
package tasks

import (
	"context"
	"fmt"
	"time"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// The errors the part answers with are the module's (assistant.ErrNotFound
// and the others); chat's pass through as they are.
var (
	ErrNotFound     = assistant.ErrNotFound
	ErrForbidden    = assistant.ErrForbidden
	ErrInvalidInput = assistant.ErrInvalidInput
	ErrConflict     = assistant.ErrConflict
)

// Defaults of the round; the wire reads the interval.
const (
	// DefaultInterval is how often the round looks for due follow-ups and
	// tasks unless ASSISTANT_TASKS_INTERVAL says otherwise.
	DefaultInterval = 15 * time.Second
	// DefaultLease is how long a claimed task stays with the instance that
	// claimed it; after it another instance wakes it again, with the same
	// attempt id, so the answer opens once.
	DefaultLease = time.Minute
	// DefaultBatch is how many due tasks one round wakes before it looks
	// again.
	DefaultBatch = 50
	// MaxAhead is how far ahead a follow-up or a task may be set.
	MaxAhead = 366 * 24 * time.Hour
)

// Service is the part's service. Every method but the round's and those
// of the long jobs' follower acts for the caller in the context
// (identity.PrincipalFrom).
type Service struct {
	Store    Store
	Chat     Chat
	Accounts Accounts
	Now      func() time.Time
	Lease    time.Duration
	Batch    int
}

// Option changes how a Service is built; tests use them.
type Option func(*Service)

// WithClock makes the service read the time from now.
func WithClock(now func() time.Time) Option { return func(s *Service) { s.Now = now } }

// NewService returns the part on its store, the chat service and identity.
func NewService(store Store, chats Chat, accounts Accounts, opts ...Option) *Service {
	s := &Service{Store: store, Chat: chats, Accounts: accounts, Now: time.Now, Lease: DefaultLease, Batch: DefaultBatch}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// Page is a page of tasks; Next is the cursor of the following one, the
// zero UUID after the last.
type Page = chat.Page[AssistantTask]

// pageOf cuts limit+1 listed items to a page; the cursor is the last id.
func pageOf(items []AssistantTask, limit int) Page {
	if len(items) <= limit {
		return Page{Items: items}
	}
	items = items[:limit]
	return Page{Items: items, Next: items[len(items)-1].ID}
}

// caller is the account a request acts for.
func caller(ctx context.Context) (identity.Principal, error) { return identity.PrincipalFrom(ctx) }

// inTx runs fn in a transaction and writes the events it added to the
// outbox in it.
func (s *Service) inTx(ctx context.Context, fn func(ctx context.Context, tx Store, events *emitter) error) error {
	return s.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		events := &emitter{tx: tx}
		if err := fn(ctx, tx, events); err != nil {
			return err
		}
		return events.flush(ctx)
	})
}

// when checks a time a task is set to: after now and within MaxAhead.
func (s *Service) when(field string, at time.Time) error {
	now := s.Now()
	if !at.After(now) || at.After(now.Add(MaxAhead)) {
		return fmt.Errorf("%w: %s: a time after now and within a year", ErrInvalidInput, field)
	}
	return nil
}
