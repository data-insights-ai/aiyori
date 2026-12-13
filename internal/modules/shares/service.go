// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package shares

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/mentions"

	"github.com/bds421/rho-kit/resilience/v2/retry"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Ports are what the service works on.
type Ports struct {
	Store    Store
	Chat     Chat
	Bodies   BodyReader
	Accounts Accounts
	People   People
	// Authors says whose links get no previews; nil: everyone's get them.
	Authors   Authors
	Groups    GroupNames
	Workspace Workspace
	// Sender is the egress client: public https only.
	Sender Sender
	// Sealer seals the secrets of the shares this side connected to, each
	// bound to its share's id (SECRETS_KEK).
	Sealer Sealer
	// SecretOf derives the secret of a share this side invited from its
	// salt and INTEGRATION_KEY (module.Core.SecretOf).
	SecretOf func(salt []byte) string
	// Limiter bounds the events each share receives; nil is unlimited.
	Limiter Limiter
	Audit   Audit
	// PublicURL is where this workspace is reached, which the other side
	// connects to (https://chat.example.org).
	PublicURL string
	// Demo refuses sharing a channel (DEMO_MODE): it sends a visitor's
	// messages out.
	Demo bool
	// Now is the clock and Random the source of codes; nil are time.Now
	// and crypto/rand.
	Now    func() time.Time
	Random io.Reader
	// Wake tells the worker a delivery was queued; nil wakes nobody.
	Wake func()
	// Retry is how a delivery is tried again; zero is
	// egress.DefaultRetryPolicy.
	Retry retry.Policy
}

// Service is what the module does. Methods that manage shares act for
// the caller in the context (identity.PrincipalFrom); those the other
// side or the core calls check its signature or no caller.
type Service struct{ p Ports }

// NewService builds the service.
func NewService(p Ports) *Service {
	if p.Now == nil {
		p.Now = time.Now
	}
	if p.Random == nil {
		p.Random = rand.Reader
	}
	if p.Wake == nil {
		p.Wake = func() {}
	}
	if p.Limiter == nil {
		p.Limiter = unlimited{}
	}
	if p.Retry.Factor == 0 {
		p.Retry = egress.DefaultRetryPolicy
	}
	return &Service{p: p}
}

func (s *Service) now() time.Time { return s.p.Now() }

// refuseInDemo refuses, in demo mode, what sends data out.
func (s *Service) refuseInDemo() error {
	if s.p.Demo {
		return fmt.Errorf("%w: sharing a channel is off on a demo instance", ErrForbidden)
	}
	return nil
}

// asAccount is ctx acting for a share's account: what it posts goes
// through chat's permission checks like anyone's.
func asAccount(ctx context.Context, accountID uuid.UUID) context.Context {
	return identity.WithPrincipal(ctx, identity.Principal{UserID: accountID, Role: identity.RoleMember})
}

// manageChannel checks that the caller may end the channel's share: its
// owners and admins, in a channel whose text the server can read.
func (s *Service) manageChannel(ctx context.Context, channelID uuid.UUID) (chat.ChannelView, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return chat.ChannelView{}, err
	}
	c, err := s.p.Chat.Channel(ctx, channelID)
	if err != nil {
		return chat.ChannelView{}, err
	}
	if c.Kind == chat.KindDirect || c.Encrypted {
		return chat.ChannelView{}, invalid("channelId", "a channel that is not direct or end-to-end encrypted")
	}
	if c.Role != chat.RoleOwner && !p.ActsAsAdmin() {
		return chat.ChannelView{}, ErrForbidden
	}
	return c, nil
}

func requireAdmin(ctx context.Context) (identity.Principal, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.Principal{}, err
	}
	if !p.ActsAsAdmin() {
		return identity.Principal{}, ErrForbidden
	}
	return p, nil
}

// emit writes the change and the channel's share.changed in one
// transaction.
func (s *Service) emit(ctx context.Context, channelID uuid.UUID, fn func(context.Context, Store) error) error {
	return s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := fn(ctx, tx); err != nil {
			return err
		}
		return tx.Emit(ctx, channelID)
	})
}

// record notes a change by the caller in ctx after it committed. Details
// name ids, never a secret.
func (s *Service) record(ctx context.Context, action audit.Action, target string, details map[string]string) {
	if s.p.Audit == nil {
		return
	}
	p, _ := identity.PrincipalFrom(ctx) // every change has a caller; a missing one records as unknown
	s.p.Audit.Record(ctx, audit.Entry{Action: action, Target: target, Actor: p.UserID, KeyID: p.KeyID, Details: details})
}

// deliver sends a signed request and checks its 2xx answer.
func (s *Service) deliver(ctx context.Context, r egress.Request) (egress.Response, error) {
	return egress.Accepted(s.p.Sender.Send(ctx, r))
}

// outcome records an attempt (egress.Outcome); a share that is gone fails
// at once.
func (s *Service) outcome(a egress.Attempt, created time.Time, status int, err error) egress.Attempt {
	if errors.Is(err, ErrNotFound) {
		a.Status, a.NextAttemptAt, a.StatusCode, a.Error = egress.DeliveryFailed, nil, status, "the share is gone"
		return a
	}
	return egress.Outcome(s.p.Retry, a, created, status, err, s.now())
}

func notFound(err error) bool {
	return errors.Is(err, chat.ErrNotFound) || errors.Is(err, chat.ErrForbidden) || errors.Is(err, ErrNotFound)
}

// maxURL bounds the other side's address.
const maxURL = 2048

func invalid(field, rule string) error {
	return fmt.Errorf("%w: %s: %s", ErrInvalidInput, field, rule)
}

// normalizeText is raw as mentions.ShortText takes it, or the rule for field.
func normalizeText(field, raw string, minLen, maxLen int) (string, error) {
	text, err := mentions.ShortText(raw, minLen, maxLen)
	if err != nil {
		return "", invalid(field, err.Error())
	}
	return text, nil
}

// dropAccount takes a share's account out of its channel again and
// disables it, when connecting failed half way.
func (s *Service) dropAccount(ctx context.Context, channelID, accountID uuid.UUID) error {
	var errs []error
	if err := s.p.Chat.DropMember(ctx, channelID, accountID); err != nil && !errors.Is(err, chat.ErrNotFound) {
		errs = append(errs, err)
	}
	if err := s.p.Accounts.DisableIntegrationAccount(ctx, accountID); err != nil {
		errs = append(errs, fmt.Errorf("disable the share's account: %w", err))
	}
	return errors.Join(errs...)
}
