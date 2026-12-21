// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net/url"
	"slices"
	"time"
	"uuid"
)

// Settings are the service's times and its public address. Zero values
// take the defaults below.
type Settings struct {
	// PublicURL is where people open Aiyori; invitation links start
	// with it.
	PublicURL *url.URL
	// InviteLifetime is how long an invitation link works (24 hours).
	InviteLifetime time.Duration
	// SessionLifetime is how long a session lasts at most (30 days).
	SessionLifetime time.Duration
	// IdleTimeout ends a session that was not used for this long (7 days).
	IdleTimeout time.Duration
	// TouchInterval limits how often a session's last use is written
	// (5 minutes), so not every request writes.
	TouchInterval time.Duration
	// CeremonyLifetime is how long a passkey ceremony may take (5 minutes).
	CeremonyLifetime time.Duration
	// Scopes are the scopes an API key may carry (from the API contract,
	// the areas' admin scopes among them).
	Scopes []string
	// ScopeRoles names, for a scope, the roles whose keys may carry it
	// (the contract's operations decide, httpapi.LoadScopes); a scope it
	// does not name is open to every role.
	ScopeRoles map[string][]Role
	// ProvisioningScopes are the scopes only a provisioning connection's
	// own key carries (SCIM, docs/explanation/provisioning.md): no person or service account chooses
	// them.
	ProvisioningScopes []string
	// APIKeyLifetime is how long a key lasts when its creator names no end
	// (90 days); MaxAPIKeyLifetime is the longest it may last (one year).
	APIKeyLifetime    time.Duration
	MaxAPIKeyLifetime time.Duration
	// Limits are the server's bounds for the workspace's upload settings
	// (from chat's limits; required).
	Limits Limits
}

// MayCarry reports whether a key of an account with role may carry scope.
func (s Settings) MayCarry(scope string, role Role) bool {
	if IsAdminScope(scope) && role != RoleAdmin {
		return false
	}
	roles, ok := s.ScopeRoles[scope]
	return !ok || slices.Contains(roles, role)
}

// Provisioning reports whether scope is a provisioning connection's own,
// which no other key carries, whoever chooses or mints it.
func (s Settings) Provisioning(scope string) bool {
	return slices.Contains(s.ProvisioningScopes, scope)
}

// Service is what the identity module does. Every method that acts for
// somebody takes the caller from the context ([PrincipalFrom]).
type Service struct {
	store Store
	// demo is demo mode (WithDemo); nil: off.
	demo       *DemoSettings
	ceremonies Ceremonies
	passkeys   Authenticator
	settings   Settings
	now        func() time.Time
	random     io.Reader
	// accessEnded runs after a disable has committed.
	accessEnded func(ctx context.Context, userID uuid.UUID)
	// keyRevoked runs after one of an account's keys was revoked.
	keyRevoked func(ctx context.Context, ownerID uuid.UUID)
	// sessionsEnded runs after sessions of an account ended.
	sessionsEnded func(ctx context.Context, userID uuid.UUID)
	// channels checks the channels a key is limited to; nil refuses every list.
	channels Channels
	audit    Audit
	// avatars keeps avatar images (WithAvatars).
	avatars BlobStore
	// startsPerPrefix and startsInAll bound the sign-ins, registrations
	// and sign-ons that start (WithStartLimits); nil: no bound.
	startsPerPrefix, startsInAll Limiter
	// accountMail mails people at their address (SetAccountMail); nil: no
	// mail.
	accountMail AccountMail
	// runtimes describe service accounts (SetRuntimes); nil: every
	// one is an external agent.
	runtimes Runtimes
}

// Option changes how a Service is built; tests use them.
type Option func(*Service)

// WithClock makes the service read the time from now.
func WithClock(now func() time.Time) Option { return func(s *Service) { s.now = now } }

// WithAccessEnded runs fn after an account was disabled, for what lives
// outside the store: the api ends the account's realtime connections.
func WithAccessEnded(fn func(ctx context.Context, userID uuid.UUID)) Option {
	return func(s *Service) { s.accessEnded = fn }
}

// WithKeyRevoked runs fn after a key of ownerID was revoked: the api
// reconnects the owner's realtime connections, and the revoked key's does
// not come back (Admit).
func WithKeyRevoked(fn func(ctx context.Context, ownerID uuid.UUID)) Option {
	return func(s *Service) { s.keyRevoked = fn }
}

// WithSessionsEnded runs fn after sessions of userID ended (sign-out,
// revocation, a provider's logout, a removed link): the api reconnects the
// account's realtime connections, and those of an ended session do not
// come back (Admit).
func WithSessionsEnded(fn func(ctx context.Context, userID uuid.UUID)) Option {
	return func(s *Service) { s.sessionsEnded = fn }
}

// WithAudit records security-relevant actions in a.
func WithAudit(a Audit) Option { return func(s *Service) { s.audit = a } }

// WithChannels lets keys be limited to channels the account can read.
func WithChannels(c Channels) Option { return func(s *Service) { s.channels = c } }

// WithAvatars keeps avatar images in blobs.
func WithAvatars(blobs BlobStore) Option { return func(s *Service) { s.avatars = blobs } }

// WithStartLimits bounds the passkey sign-ins, registrations and sign-ons
// with a provider that start: perPrefix those of one client prefix
// (ClientKey), inAll those from every address together, a high
// backstop. Each start keeps its state in Redis until it ends or expires,
// and Redis refuses every write, the rate limits' too, once it is full. A
// start past a limit is ErrRateLimited before it keeps anything. Under an
// attack from many prefixes the backstop slows sign-ins down for everyone
// rather than let Redis fill and the whole API fail; a start bound to an
// invitation does not count against it, so it cannot lock the invited out.
func WithStartLimits(perPrefix, inAll Limiter) Option {
	return func(s *Service) { s.startsPerPrefix, s.startsInAll = perPrefix, inAll }
}

// SetAccountMail hands the service the module that mails people at their
// account's address (module.Ports.AccountMail), before it serves.
func (s *Service) SetAccountMail(m AccountMail) { s.accountMail = m }

// SetRuntimes hands the service the module that derives service
// accounts' runtimes (module.Ports.Runtimes), before it serves.
func (s *Service) SetRuntimes(r Runtimes) { s.runtimes = r }

// NewService builds the service.
func NewService(store Store, ceremonies Ceremonies, passkeys Authenticator, settings Settings, opts ...Option) (*Service, error) {
	if settings.PublicURL == nil || settings.PublicURL.Scheme != "https" || settings.PublicURL.Host == "" {
		return nil, errors.New("identity: PublicURL must be an https URL")
	}
	if settings.Limits.MaxUploadSize <= 0 || settings.Limits.MaxAttachments <= 0 {
		return nil, errors.New("identity: Limits must be positive")
	}
	settings.InviteLifetime = cmp.Or(settings.InviteLifetime, 24*time.Hour)
	settings.SessionLifetime = cmp.Or(settings.SessionLifetime, 30*24*time.Hour)
	settings.IdleTimeout = cmp.Or(settings.IdleTimeout, 7*24*time.Hour)
	settings.TouchInterval = cmp.Or(settings.TouchInterval, 5*time.Minute)
	settings.CeremonyLifetime = cmp.Or(settings.CeremonyLifetime, 5*time.Minute)
	settings.APIKeyLifetime = cmp.Or(settings.APIKeyLifetime, 90*24*time.Hour)
	settings.MaxAPIKeyLifetime = cmp.Or(settings.MaxAPIKeyLifetime, 365*24*time.Hour)
	s := &Service{
		store: store, ceremonies: ceremonies, passkeys: passkeys, settings: settings,
		now: time.Now, random: rand.Reader, accessEnded: func(context.Context, uuid.UUID) {}, keyRevoked: func(context.Context, uuid.UUID) {},
		sessionsEnded: func(context.Context, uuid.UUID) {}, audit: noAudit{},
	}
	for _, opt := range opts {
		opt(s)
	}
	return s, nil
}
