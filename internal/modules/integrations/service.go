// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrations

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/mentions"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"

	"github.com/data-insights-ai/aiyori/internal/egress"

	"github.com/bds421/rho-kit/core/v2/redact"
	"github.com/bds421/rho-kit/resilience/v2/retry"
)

// Deps are what the service cannot work without.
type Deps struct {
	Store    Store
	Chat     Chat
	Polls    Polls
	Bodies   BodyReader
	Accounts Accounts
	Sender   Sender
	Fetcher  Fetcher
	Hosts    Hosts
	// SecretOf derives a webhook's or a command's signing secret from
	// its salt and INTEGRATION_KEY (module.Core.SecretOf); a new key
	// changes every secret.
	SecretOf func(salt []byte) string
	// Sealer seals the bearer tokens integrations send (ChangeBearer).
	Sealer Sealer
	// PublicURL is where Aiyori is reached from outside, for the URL of
	// an incoming webhook (https://chat.example.org).
	PublicURL string
}

// Ports are the service's collaborators and settings as NewService set
// them, which the parts in internal/webhooks and internal/slashcommands
// build on (Service.Ports).
type Ports struct {
	Deps
	Random  io.Reader
	Now     func() time.Time
	Limiter Limiter
	// Others are the other modules' slash commands (WithCommandSources).
	Others func() []module.SlashCommands
	Retry  retry.Policy
	// Lease is how long a delivery in progress is held before another
	// worker may take it again: longer than one attempt, the request
	// (egress.RequestTimeout) and posting its reply.
	Lease time.Duration
	// Keep is how long the delivery log is kept.
	Keep  time.Duration
	Waker func()
	// Invocations log deliveries to agents and send envelopes
	// (WithInvocations).
	Invocations Invocations
}

// Service is what the integrations module does. Methods that manage
// integrations act for the caller in the context (identity.PrincipalFrom).
type Service struct {
	p     Ports
	audit Audit
	// demo refuses what sends a demo visitor's data out (WithDemo).
	demo bool
	// privileges answers, on each attempt of a workflow's call, whether
	// the workflow may still reach a host admins listed as internal
	// (UseWorkflowPrivileges); none answers no.
	privileges atomic.Pointer[privilegesOf]
	// posts posts a copied incoming webhook's message through its
	// workflow (UseWorkflowPosts).
	posts atomic.Pointer[postsOf]
}

// Ports returns a copy of what the service was built on, so a part reads
// the same collaborators but cannot change the service's.
func (s *Service) Ports() Ports { return s.p }

// Option changes how a Service is built; tests use them.
type Option func(*Service)

// WithClock makes the service read the time from now.
func WithClock(now func() time.Time) Option { return func(s *Service) { s.p.Now = now } }

// WithRandom makes the service draw tokens and salts from r.
func WithRandom(r io.Reader) Option { return func(s *Service) { s.p.Random = r } }

// WithLimiter bounds the messages of each incoming webhook.
func WithLimiter(l Limiter) Option { return func(s *Service) { s.p.Limiter = l } }

// WithCommandSources gives the other modules' slash commands, asked after
// the built-in and the integrations' ones (module.Core.SlashCommands); a
// name an earlier source has wins.
func WithCommandSources(others func() []module.SlashCommands) Option {
	return func(s *Service) { s.p.Others = others }
}

// WithRetryPolicy changes how outgoing webhooks are retried.
func WithRetryPolicy(p retry.Policy) Option { return func(s *Service) { s.p.Retry = p } }

// WithWake is how a queued delivery wakes the worker (batchworker.Wake).
func WithWake(wake func()) Option { return func(s *Service) { s.p.Waker = wake } }

// WithDemo is demo mode (DEMO_MODE): nothing sends a visitor's data to
// other servers. Creating an outgoing webhook or a slash command,
// are refused (ErrForbidden).
func WithDemo() Option { return func(s *Service) { s.demo = true } }

// RefuseInDemo refuses, in demo mode, what sends data out.
func (s *Service) RefuseInDemo(what string) error {
	if s.demo {
		return fmt.Errorf("%w: %s is off on a demo instance", ErrForbidden, what)
	}
	return nil
}

// NewService builds the service.
func NewService(d Deps, opts ...Option) (*Service, error) {
	if d.SecretOf == nil {
		return nil, redact.Safe("integrations: no INTEGRATION_KEY to derive the signing secrets from")
	}
	if d.Sealer == nil {
		return nil, redact.Safe("integrations: no SECRETS_KEK to seal the bearer tokens with")
	}
	if d.Hosts == nil {
		return nil, errors.New("integrations: no list of internal hosts")
	}
	s := &Service{audit: noAudit{}, p: Ports{
		Deps: d, Random: rand.Reader, Now: time.Now, Limiter: unlimited{},
		Retry: egress.DefaultRetryPolicy, Lease: time.Minute, Keep: 30 * 24 * time.Hour, Waker: func() {},
		Others:      func() []module.SlashCommands { return nil },
		Invocations: noInvocations{},
	}}
	for _, opt := range opts {
		opt(s)
	}
	return s, nil
}

// AsAccount is ctx acting for an integration's account: what it posts
// and reads goes through chat's permission checks like anyone's.
func AsAccount(ctx context.Context, accountID uuid.UUID) context.Context {
	return identity.WithPrincipal(ctx, identity.Principal{UserID: accountID, Role: identity.RoleMember})
}

// Managed is a channel the caller manages.
type Managed struct {
	Caller  identity.Principal
	Channel chat.ChannelView
}

// ManageChannel checks that the caller may manage the channel's webhooks:
// its owners and admins, in a channel (not a direct conversation) whose
// text the server can read.
func (s *Service) ManageChannel(ctx context.Context, channelID uuid.UUID) (Managed, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Managed{}, err
	}
	c, err := s.p.Chat.Channel(ctx, channelID)
	if err != nil {
		return Managed{}, err
	}
	if c.Kind == chat.KindDirect || c.Encrypted {
		return Managed{}, fmt.Errorf("%w: channelId: webhooks need a channel that is not direct or end-to-end encrypted", ErrInvalidInput)
	}
	if c.Role != chat.RoleOwner && !p.ActsAsAdmin() {
		return Managed{}, ErrForbidden
	}
	return Managed{Caller: p, Channel: c}, nil
}

// RequireAdmin is the caller when they act as an admin, ErrForbidden
// otherwise: what is not bound to a channel, such as a command, only an
// admin manages.
func RequireAdmin(ctx context.Context) (identity.Principal, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.Principal{}, err
	}
	if !p.ActsAsAdmin() {
		return identity.Principal{}, ErrForbidden
	}
	return p, nil
}

// Emit writes the change and its event in one transaction.
func (s *Service) Emit(ctx context.Context, e Event, fn func(context.Context, Store) error) error {
	return s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := fn(ctx, tx); err != nil {
			return err
		}
		return tx.Emit(ctx, e)
	})
}

// Insert stores a new integration with its event e in one transaction.
func (s *Service) Insert(ctx context.Context, e Event, i Integration) error {
	return s.Emit(ctx, e, func(ctx context.Context, tx Store) error { return tx.InsertIntegration(ctx, i) })
}

// Update stores a changed integration with its event e in one
// transaction; ErrCopied when the upgrade copied it since it was read.
func (s *Service) Update(ctx context.Context, e Event, i Integration) error {
	return s.Emit(ctx, e, func(ctx context.Context, tx Store) error {
		if err := tx.LockUncopied(ctx, i.ID); err != nil {
			return err
		}
		return tx.UpdateIntegration(ctx, i)
	})
}

// Delete removes the webhook or command i with its event e in one
// transaction, which also closes its agent's firings still open
// (Invocations.Removed): its queued deliveries go with it. ErrCopied
// when the upgrade copied it since it was read.
func (s *Service) Delete(ctx context.Context, e Event, i Integration) error {
	return s.Emit(ctx, e, func(ctx context.Context, tx Store) error {
		if err := tx.LockUncopied(ctx, i.ID); err != nil {
			return err
		}
		if err := tx.DeleteIntegration(ctx, i.ID); err != nil {
			return err
		}
		return s.p.Invocations.Removed(ctx, i.AccountID)
	})
}

// Issue gives a new integration of kind its secret: a token for an
// incoming webhook, a salt for the others.
func (s *Service) Issue(i *Integration) (Issued, error) {
	if i.Kind == KindIncoming {
		token, hash, err := newToken(s.p.Random)
		if err != nil {
			return Issued{}, err
		}
		salt, err := egress.NewSalt(s.p.Random)
		if err != nil {
			return Issued{}, err
		}
		i.TokenHash, i.SecretSalt = hash, salt
		return Issued{Integration: *i, Secret: token, URL: s.hookURL(i.ID, token), SigningSecret: s.p.SecretOf(salt)}, nil
	}
	salt, err := egress.NewSalt(s.p.Random)
	if err != nil {
		return Issued{}, err
	}
	i.SecretSalt = salt
	return Issued{Integration: *i, Secret: s.p.SecretOf(salt)}, nil
}

// hookURL is the URL an outside tool posts to; the token goes in the
// query, since the access log records paths (docs/adr/0013-egress.md).
func (s *Service) hookURL(id uuid.UUID, token string) string {
	return strings.TrimRight(s.p.PublicURL, "/") + "/api/v1/hooks/" + id.String() + "?token=" + token
}

// NotFound turns chat's "not found" of a lost access into ours.
func NotFound(err error) bool {
	return chat.Unreadable(err) || errors.Is(err, ErrNotFound)
}

// Post posts as the integration's account, after integrations' own rule:
// only one an admin created may mention a whole channel. Chat's rule for
// its members applies on top (chat.Settings).
func (s *Service) Post(ctx context.Context, i Integration, channelID uuid.UUID, in chat.NewMessage) (chat.MessageView, error) {
	if err := MayNotify(i, in.Markdown); err != nil {
		return chat.MessageView{}, err
	}
	return s.p.Chat.Post(AsAccount(ctx, i.AccountID), channelID, in)
}

// MayNotify refuses a mention of the whole channel by an integration an
// admin did not create (ErrNotifyAllRefused), so a channel owner's webhook
// cannot page everyone.
func MayNotify(i Integration, markdown string) error {
	if !i.Privileged && mentions.OfChannel(markdown) {
		return ErrNotifyAllRefused
	}
	return nil
}

// DropAccount ends an integration's account: it leaves the channel and is
// disabled, so nothing posts or reads as it any more. Its messages stay.
func (s *Service) DropAccount(ctx context.Context, i Integration) error {
	var errs []error
	if i.ChannelID != (uuid.UUID{}) {
		if err := s.p.Chat.RemoveMember(ctx, i.ChannelID, i.AccountID); err != nil && !errors.Is(err, chat.ErrNotFound) {
			errs = append(errs, err)
		}
	}
	if err := s.p.Accounts.DisableIntegrationAccount(ctx, i.AccountID); err != nil {
		errs = append(errs, fmt.Errorf("disable the integration's account: %w", err))
	}
	return errors.Join(errs...)
}

// Deliveries pages the deliveries of the integration id, as a webhook's
// and a command's operations list them; to a caller who is no admin
// with the reason a delivery failed as egress.Attempt.Plain gives it.
func (s *Service) Deliveries(ctx context.Context, id, before uuid.UUID, limit int) (chat.Page[Delivery], error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return chat.Page[Delivery]{}, err
	}
	return chat.Paginate(before, limit, func(before uuid.UUID, n int) ([]Delivery, error) {
		log, err := s.p.Store.Deliveries(ctx, id, before, n)
		for i := range log {
			if !p.ActsAsAdmin() {
				log[i].Attempt = log[i].Plain()
			}
		}
		return log, err
	}, func(d Delivery) uuid.UUID { return d.ID })
}
