// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package meetings

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/mentions"

	"github.com/bds421/rho-kit/auth/oauth2/v2"
	"github.com/bds421/rho-kit/resilience/v2/retry"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Chat is what the feeds do in conversations; chat.Service answers it.
// Every call acts for the principal in ctx: the caller, or a feed's
// account (asAccount).
type Chat interface {
	Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error)
	Members(ctx context.Context, channelID uuid.UUID) ([]chat.Member, error)
	AddMember(ctx context.Context, channelID, userID uuid.UUID) (chat.Member, error)
	RemoveMember(ctx context.Context, channelID, userID uuid.UUID) error
	// DropMember removes a feed's account without a caller, for the feeds
	// of a deleted account and those whose creator lost access.
	DropMember(ctx context.Context, channelID, userID uuid.UUID) error
	// CanPost checks a post where a call's card goes, before the tool
	// creates the call.
	CanPost(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) error
	Post(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) (chat.MessageView, error)
	// Message is a message the caller reads, for a call's thread.
	Message(ctx context.Context, id uuid.UUID) (chat.MessageView, error)
	Upload(ctx context.Context, channelID uuid.UUID, in chat.Upload) (chat.Attachment, error)
	// WakeAssistant opens an assistant's answer that no message asked,
	// for the summary of a meeting's transcript.
	WakeAssistant(ctx context.Context, r wake.Request) error
}

// Accounts creates the service accounts feeds post as and disables them
// when a feed goes; the identity service answers it.
type Accounts interface {
	CreateIntegrationAccount(ctx context.Context, displayName string) (identity.User, error)
	DisableIntegrationAccount(ctx context.Context, accountID uuid.UUID) error
}

// Audit records the changes of apps and feeds; the audit log satisfies it.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}

// Sealer seals secrets at rest bound to what they belong to: rho-kit's
// envelope Box over SECRETS_KEK, for the apps' secrets and the feeds'
// tokens, which only the api uses.
type Sealer interface {
	Seal(ctx context.Context, plain []byte, binding ...string) ([]byte, error)
	Open(ctx context.Context, sealed []byte, binding ...string) ([]byte, error)
}

// Ports are what the service works on.
type Ports struct {
	Store    Store
	Chat     Chat
	Accounts Accounts
	Audit    Audit
	// Tools are the meeting tools whose transcripts come in, Providers
	// those that create video calls.
	Tools     map[Tool]Client
	Providers map[Tool]Provider
	// Connections are the people's own connections to the call
	// providers, which the connectors module keeps (ADR 0029), and
	// CallApps whether it keeps a provider's installation app.
	Connections Connections
	CallApps    CallApps
	// Secrets seals the apps' secrets (SECRETS_KEK, as sign-on's client
	// secrets), Tokens the feeds' tokens (SECRETS_KEK
	// too, as the built-in connectors'; the api alone uses them).
	Secrets, Tokens Sealer
	Kinds           Kinds
	Principals      Principals
	// OAuth is rho-kit's Connector: the pending sign-ins (for signInTTL),
	// the code exchange and the refresh at a tool, through the egress
	// client's Meetings.
	OAuth *oauth2.Connector
	// PublicURL is where Aiyori is reached from outside, for the tools'
	// redirect and event URLs (https://chat.example.org).
	PublicURL string
	// Demo refuses what sends a demo visitor's data out (DEMO_MODE):
	// setting up a tool, connecting a channel or an account.
	Demo bool
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// Wake tells the worker an import was queued; nil wakes nobody.
	Wake func()
	// Retry is how an import is tried again; zero is
	// egress.DefaultRetryPolicy.
	Retry retry.Policy
	// Logger notes what fails after the caller got their answer; nil
	// discards it.
	Logger *slog.Logger
}

// Service is what the module does. Methods that manage apps and feeds
// act for the caller in the context (identity.PrincipalFrom).
type Service struct{ Ports }

// NewService builds the service.
func NewService(p Ports) *Service {
	if p.Now == nil {
		p.Now = time.Now
	}
	if p.Wake == nil {
		p.Wake = func() {}
	}
	if p.Retry.Factor == 0 {
		p.Retry = egress.DefaultRetryPolicy
	}
	if p.Logger == nil {
		p.Logger = slog.New(slog.DiscardHandler)
	}
	return &Service{Ports: p}
}

// RefuseInDemo refuses, in demo mode, what sends data out.
func (s *Service) RefuseInDemo() error {
	if s.Demo {
		return fmt.Errorf("%w: a meeting tool is off on a demo instance", ErrForbidden)
	}
	return nil
}

// AsAccount is ctx acting for a feed's account: what it posts goes
// through chat's permission checks like anyone's.
func AsAccount(ctx context.Context, accountID uuid.UUID) context.Context {
	return identity.WithPrincipal(ctx, identity.Principal{UserID: accountID, Role: identity.RoleMember})
}

// ManageChannel checks that the caller may manage the channel's feeds:
// its owners and admins, in a channel (not a direct conversation) whose
// text the server can read.
func (s *Service) ManageChannel(ctx context.Context, channelID uuid.UUID) (chat.ChannelView, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return chat.ChannelView{}, err
	}
	c, err := s.Chat.Channel(ctx, channelID)
	if err != nil {
		return chat.ChannelView{}, err
	}
	if c.Kind == chat.KindDirect || c.Encrypted {
		return chat.ChannelView{}, Invalid("channelId", "a channel that is not direct or end-to-end encrypted")
	}
	if c.Role != chat.RoleOwner && !p.ActsAsAdmin() {
		return chat.ChannelView{}, ErrForbidden
	}
	return c, nil
}

// RequireAdmin is the caller when they act as an admin; ErrForbidden
// otherwise.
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
func (s *Service) Emit(ctx context.Context, c Change, fn func(context.Context, Store) error) error {
	return s.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := fn(ctx, tx); err != nil {
			return err
		}
		return tx.Emit(ctx, c)
	})
}

// Record notes a change by the caller in ctx after it committed. Details
// name ids, never a secret.
func (s *Service) Record(ctx context.Context, action audit.Action, target string, details map[string]string) {
	if s.Audit == nil {
		return
	}
	p, _ := identity.PrincipalFrom(ctx) // every change has a caller; a missing one records as unknown
	s.Audit.Record(ctx, audit.Entry{Action: action, Target: target, Actor: p.UserID, KeyID: p.KeyID, Details: details})
}

// DropAccount takes a feed's account out of its channel with leave and
// disables it.
func (s *Service) DropAccount(ctx context.Context, f Feed, leave func(context.Context, uuid.UUID, uuid.UUID) error) error {
	var errs []error
	if err := leave(ctx, f.ChannelID, f.AccountID); err != nil && !errors.Is(err, chat.ErrNotFound) {
		errs = append(errs, err)
	}
	if err := s.Accounts.DisableIntegrationAccount(ctx, f.AccountID); err != nil {
		errs = append(errs, fmt.Errorf("disable the feed's account: %w", err))
	}
	return errors.Join(errs...)
}

// Invalid is ErrInvalidInput for field, which breaks rule.
func Invalid(field, rule string) error {
	return fmt.Errorf("%w: %s: %s", ErrInvalidInput, field, rule)
}

// NormalizeText is raw as mentions.ShortText takes it, or the rule for field.
func NormalizeText(field, raw string, minLen, maxLen int) (string, error) {
	text, err := mentions.ShortText(raw, minLen, maxLen)
	if err != nil {
		return "", Invalid(field, err.Error())
	}
	return text, nil
}

// MeetingRef is a meeting's ID or an instance's UUID as tools write them.
var MeetingRef = regexp.MustCompile(`^[A-Za-z0-9+/=_-]{1,64}$`)

// NotReadable reports chat's refusals of a lost access.
func NotReadable(err error) bool {
	return errors.Is(err, chat.ErrNotFound) || errors.Is(err, chat.ErrForbidden) || errors.Is(err, chat.ErrArchived)
}

// SessionCaller is the caller of a browser session: connecting a channel
// or an account creates access, which no key may (ADR 0009).
func SessionCaller(ctx context.Context) (identity.Principal, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return p, err
	}
	if p.ViaKey() || p.SessionID == (uuid.UUID{}) {
		return p, ErrForbidden
	}
	return p, nil
}
