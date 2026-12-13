// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package drafts keeps the posts people started and have not sent, one per
// person and place (a channel, or a thread in it), on the server so they
// follow them to every device. It reads no other module's tables
// (README.md).
package drafts

import (
	"context"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// ModuleName is the module's name, which the modules that need it name.
const ModuleName = "drafts"

// Service is what the drafts module does. Every method acts for the
// caller in the context (identity.PrincipalFrom), but those compliance
// calls.
type Service struct {
	store Store
	chat  Chat
	now   func() time.Time
}

// Option changes how a Service is built; tests use them.
type Option func(*Service)

// WithClock makes the service read the time from now.
func WithClock(now func() time.Time) Option { return func(s *Service) { s.now = now } }

// NewService returns the service on its store and the chat service.
func NewService(store Store, chats Chat, opts ...Option) *Service {
	s := &Service{store: store, chat: chats, now: time.Now}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// Page is a page of a person's drafts and the cursor of the next.
type Page = module.KeyPage[Draft]

// caller is the account a request acts for.
func caller(ctx context.Context) (identity.Principal, error) { return identity.PrincipalFrom(ctx) }

// poster is the caller when they may post: a key needs chat:write, as a
// draft is a post being written.
func poster(ctx context.Context) (identity.Principal, error) {
	p, err := caller(ctx)
	if err != nil {
		return identity.Principal{}, err
	}
	if !p.Allows(identity.ScopeChatWrite) {
		return identity.Principal{}, fmt.Errorf("%w: the API key needs the scope %s", ErrForbidden, identity.ScopeChatWrite)
	}
	return p, nil
}

// reach hides a draft in a channel a key limited to channels does not
// reach (ADR 0009).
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
