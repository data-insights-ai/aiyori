// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package reminders keeps a person's reminders of a message or of a text,
// marks them due in its round and tells notify, which shows them in the
// bell, the inbox and the alerts. It reads no other module's tables
// (README.md).
package reminders

import (
	"context"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// ModuleName is the module's name, which the modules that need it name.
const ModuleName = "reminders"

// Bounds of what one person keeps; they protect the database from a
// runaway script, not people from planning.
const (
	// MaxReminders is how many reminders one person may keep at once.
	MaxReminders = 200
	// MaxItemReminders is how many reminders of action items (RemindOf)
	// one person may have at once, apart from their own.
	MaxItemReminders = 200
	// MaxPerAssistant is how many pending reminders one assistant may
	// have set (RemindFor).
	MaxPerAssistant = 1000
	// MaxPerWorkflow is how many pending reminders one workflow's account
	// may have set (RemindFromWorkflow).
	MaxPerWorkflow = 1000
	// MaxAhead is how far ahead a reminder may be set.
	MaxAhead = 366 * 24 * time.Hour
	// maxReminderText bounds a reminder's text, in characters.
	maxReminderText = 1000
)

// Defaults of the round; the wire reads the interval.
const (
	// DefaultInterval is how often the round looks for due reminders
	// unless REMINDERS_INTERVAL says otherwise: a reminder is due at most
	// this late.
	DefaultInterval = 15 * time.Second
	// DefaultBatch is how many due reminders one transaction marks.
	DefaultBatch = 50
)

// Service is what the reminders module does. Every method but the round's
// and DropReminder acts for the caller in the context
// (identity.PrincipalFrom).
type Service struct {
	store    Store
	chat     Chat
	accounts Accounts
	now      func() time.Time
	batch    int
}

// Option changes how a Service is built; tests use them.
type Option func(*Service)

// WithClock makes the service read the time from now.
func WithClock(now func() time.Time) Option { return func(s *Service) { s.now = now } }

// NewService returns the service on its store, chat and identity.
func NewService(store Store, chats Chat, accounts Accounts, opts ...Option) *Service {
	s := &Service{store: store, chat: chats, accounts: accounts, now: time.Now, batch: DefaultBatch}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// caller is the account a request acts for.
func caller(ctx context.Context) (identity.Principal, error) { return identity.PrincipalFrom(ctx) }

// reach hides an item in a channel a key limited to channels does not
// reach (ADR 0009); a text reminder is in none.
func reach(p identity.Principal, channelID uuid.UUID) error {
	if !p.Reaches(channelID) {
		return ErrNotFound
	}
	return nil
}

// inTx runs fn in a transaction and writes the events it added to the
// outbox in it.
func (s *Service) inTx(ctx context.Context, fn func(ctx context.Context, tx Store, events *emitter) error) error {
	return s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		events := &emitter{tx: tx}
		if err := fn(ctx, tx, events); err != nil {
			return err
		}
		return events.flush(ctx)
	})
}

// when checks a time a reminder is set to: after now and within MaxAhead.
func (s *Service) when(field string, at time.Time) error {
	now := s.now()
	if !at.After(now) || at.After(now.Add(MaxAhead)) {
		return fmt.Errorf("%w: %s: a time after now and within a year", ErrInvalidInput, field)
	}
	return nil
}

// Page is a page of a person's reminders and the cursor of the next.
type Page = module.KeyPage[Reminder]
