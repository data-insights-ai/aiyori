// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package memory keeps what a channel remembers and what a person tells
// their assistants to keep: a channel's decisions, open questions and
// action items, which assistants propose and people confirm, and a
// person's notes for their own assistants. Assistants read both at the
// start of a run, as data. It checks access through the chat service,
// reminds an action item's owner through the reminders module and reads no
// other module's tables (README.md).
package memory

import (
	"context"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// ModuleName is the module's name, which the modules that need it name.
const ModuleName = "memory"

// Bounds of what is kept; they protect the database and the model's
// context from a runaway model or script, not people from deciding.
const (
	// MaxPerProposal is how many entries one proposal holds at most.
	MaxPerProposal = 20
	// MaxProposed is how many proposals a channel holds at once, waiting
	// for a person.
	MaxProposed = 200
	// MaxEntries is how many entries a channel keeps at most.
	MaxEntries = 5000
	// MaxRemembered is how many confirmed entries a run reads at most.
	MaxRemembered = 100
	// MaxNotes is how many notes a person keeps for one assistant.
	MaxNotes = 50
	// MaxAhead is how far ahead an action item may be due: a reminder's
	// reach (reminders.MaxAhead).
	MaxAhead = 366 * 24 * time.Hour
	// expireBatch is how many entries one statement of the retention
	// sweep removes.
	expireBatch = 1000
)

// Service is the module's facade: what other modules call (the record's
// proposals and what a run remembers, an owner's notes for a run), a
// person's data and a visitor's traces, and the ports the parts in
// internal/record and internal/notes build on. Every method but those for
// compliance and the work role's runs acts for the caller in the context
// (identity.PrincipalFrom).
type Service struct {
	p Ports
	// demo limits changes to one's own entries (WithDemo), and makes the
	// retention sweep look for the visitors identity deleted (ForgetErased).
	demo bool
	// sweepPage is how many ids ForgetErased reads and clears at once.
	sweepPage int
	// held says which messages legal holds keep (chat's
	// records.Service.HeldAmong, WithHolds); retention and a deletion
	// keep their entries.
	held   func(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
	record Record
}

// Option changes how a Service is built; tests use them.
type Option func(*Service)

// WithClock makes the service read the time from now.
func WithClock(now func() time.Time) Option { return func(s *Service) { s.p.Now = now } }

// WithHolds sets which messages legal holds keep; without it retention
// and a deletion fail rather than remove what a hold may keep.
func WithHolds(held func(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)) Option {
	return func(s *Service) { s.held = held }
}

// NewService builds the service: chats checks access to channels and
// messages, accounts tells people from assistants, reminders reminds an
// action item's owner.
func NewService(store Store, chats Chat, accounts Accounts, reminders Reminders, opts ...Option) *Service {
	s := &Service{p: Ports{Store: store, Chat: chats, Accounts: accounts, Reminders: reminders, Now: time.Now}, sweepPage: identity.ErasedPage}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// Ports are the root's collaborators and clock as NewService set them,
// which the parts in internal/record and internal/notes build on.
type Ports struct {
	Store     Store
	Chat      Chat
	Accounts  Accounts
	Reminders Reminders
	Now       func() time.Time
}

// Ports returns a copy of what the root was built on, so a part reads
// the same collaborators but cannot change the root's.
func (s *Service) Ports() Ports { return s.p }

// Page is one page of a list and the cursor of the next one.
type Page[T any] = chat.Page[T]

// InTx runs fn in a transaction and writes the events it adds in the same
// transaction, so a change and its realtime events commit together.
func (s *Service) InTx(ctx context.Context, fn func(ctx context.Context, tx Store, events *Emitter) error) error {
	return s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		events := &Emitter{tx: tx}
		if err := fn(ctx, tx, events); err != nil {
			return err
		}
		return events.flush(ctx)
	})
}

// Person is the caller, who must be a person: nothing proposed counts
// until a person confirms it, so an assistant or a service account keeps
// no record.
func (s *Service) Person(ctx context.Context) (identity.Principal, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.Principal{}, err
	}
	kinds, err := s.p.Accounts.Kinds(ctx, []uuid.UUID{p.UserID})
	if err != nil {
		return identity.Principal{}, err
	}
	if kinds[p.UserID] != identity.KindPerson {
		return identity.Principal{}, fmt.Errorf("%w: only a person confirms, changes or removes entries and notes", ErrForbidden)
	}
	return p, nil
}
