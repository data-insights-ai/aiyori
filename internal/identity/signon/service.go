// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package signon is identity's single sign-on (docs/explanation/sign-on.md): the OpenID
// Connect and SAML providers admins configure, the links of accounts to a
// provider's subject, the workspace's rules for both, the sign-in flow and
// the providers' back-channel logout. It is a part of identity's core, not
// a module: it creates and restores access, and its account, invitation,
// link and session steps run in identity's one transaction, on identity's
// Kernel. oidc implements its Flow on rho-kit's auth/oauth2, saml its
// SAMLFlow on rho-kit's auth/saml.
package signon

import (
	"context"
	"errors"
	"log/slog"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/sessions"
)

// Store is identity's store with the providers, links and rules of single
// sign-on. internal/identity/postgres implements it.
type Store interface {
	identity.Store
	// SignOnProviders lists the providers by name; InsertSignOnProvider
	// returns identity.ErrConflict for an issuer and client that exist;
	// UpdateSignOnProvider identity.ErrConflict too when the row is no
	// longer as it was at readAt; the others identity.ErrNotFound for an
	// unknown id.
	SignOnProviders(ctx context.Context) ([]SignOnProvider, error)
	SignOnProvider(ctx context.Context, id uuid.UUID) (SignOnProvider, error)
	InsertSignOnProvider(ctx context.Context, p SignOnProvider) error
	UpdateSignOnProvider(ctx context.Context, p SignOnProvider, readAt time.Time) error
	DeleteSignOnProvider(ctx context.Context, id uuid.UUID) error
	// LockSignOnProvider holds a provider until the transaction ends, for
	// deleting it; identity.ErrNotFound for an unknown id.
	LockSignOnProvider(ctx context.Context, id uuid.UUID) error
	// UpdateSAMLMetadata sets a saml provider's SSO URL and certificates
	// while the row is as it was at readAt, and reports whether it was.
	UpdateSAMLMetadata(ctx context.Context, p SignOnProvider, readAt time.Time) (bool, error)
	// LockSignOnIssuers serializes changes of providers' issuers until
	// the transaction ends; SignOnProvidersOfIssuer lists those of one.
	LockSignOnIssuers(ctx context.Context) error
	SignOnProvidersOfIssuer(ctx context.Context, issuer string) ([]SignOnProvider, error)
	// InsertSignOnLink returns identity.ErrSignOnTaken when the provider
	// and the subject are linked already.
	InsertSignOnLink(ctx context.Context, l identity.SignOnLink) error
	// SignOnLinkBySubject finds the link of a provider's subject.
	SignOnLinkBySubject(ctx context.Context, providerID uuid.UUID, subject string) (identity.SignOnLink, error)
	// DeleteSignOnLinksOfProvider removes a provider's links and counts them.
	DeleteSignOnLinksOfProvider(ctx context.Context, providerID uuid.UUID) (int, error)
	TouchSignOnLink(ctx context.Context, id uuid.UUID, at time.Time) error
	// DeleteSignOnLink removes one of the user's links; identity.ErrNotFound otherwise.
	DeleteSignOnLink(ctx context.Context, id, userID uuid.UUID) error
	// MarkSignOnRefused takes the telling of a refused sign-on for the
	// account at at, unless one was taken after since; false then.
	MarkSignOnRefused(ctx context.Context, id uuid.UUID, at, since time.Time) (bool, error)
	// EndSignOnSessions revokes the live sessions of scope and returns them.
	EndSignOnSessions(ctx context.Context, scope SignOnSessions, at time.Time) ([]identity.Session, error)
	// EndLinkSessions revokes the live sessions a link started and returns
	// them.
	EndLinkSessions(ctx context.Context, linkID uuid.UUID, at time.Time) ([]identity.Session, error)
	// EndProviderSessions revokes the live sessions a provider started and
	// returns them.
	EndProviderSessions(ctx context.Context, providerID uuid.UUID, at time.Time) ([]identity.Session, error)
	// SignOnProviderRemoval counts what removing a provider takes away.
	SignOnProviderRemoval(ctx context.Context, providerID uuid.UUID) (ProviderRemoval, error)
	// ProvisioningAccountsOfProvider lists the service accounts a
	// provider's provisioning calls with (identity.ProvisioningAccount).
	ProvisioningAccountsOfProvider(ctx context.Context, providerID uuid.UUID) ([]uuid.UUID, error)
	// CountSignOnLinksOfProvider is how many links a provider has.
	CountSignOnLinksOfProvider(ctx context.Context, providerID uuid.UUID) (int, error)
	UpdateSignOnRules(ctx context.Context, r identity.SignOnRules) error
}

// Secrets seals what identity stores but must not keep readable, a
// provider's client secret, bound to its record. internal/app gives it
// rho-kit's envelope Box over SECRETS_KEK.
type Secrets interface {
	Seal(ctx context.Context, plain []byte, binding ...string) ([]byte, error)
	Open(ctx context.Context, sealed []byte, binding ...string) ([]byte, error)
}

// Browser is the browser's side of one sign-on step, the HTTP request and
// its response. The domain only passes it on: the httpapi adapter makes
// it, and the Flow adapter reads and sets the flow's binding cookie
// through it, so HTTP stays out of the domain.
type Browser any

// ClientOf finds the client of a sign-on provider again by its ID; a
// provider removed since the sign-in started is refused.
type ClientOf func(ctx context.Context, providerID uuid.UUID) (SignOnClient, error)

// Flow runs the browser side of an OpenID Connect sign-in: Start
// binds a pending sign-in to the browser and returns the provider's URL,
// Finish verifies the provider's answer, finding the client again by its
// provider, and VerifyLogout checks the provider's back-channel logout
// token. It sets no session; identity does. internal/identity/signon/oidc
// implements it on rho-kit's auth/oauth2.Flow.
type Flow interface {
	Start(ctx context.Context, browser Browser, req SignOnRequest) (string, error)
	Finish(ctx context.Context, browser Browser, client ClientOf) (SignOnAnswer, error)
	// VerifyLogout checks a back-channel logout token the provider of
	// client posted and runs admit on it once it verified and its jti is
	// recorded; it fails with ErrLogoutInvalid, ErrLogoutReplayed or
	// LogoutKeysBusyError. An error of admit is returned and the jti
	// forgotten, so the provider may send the token again.
	VerifyLogout(ctx context.Context, client SignOnClient, token string, admit func(context.Context, SignOnLogout) error) error
}

// Service is identity's single sign-on, on identity's Kernel.
type Service struct {
	kernel  identity.Kernel
	store   Store
	flow    Flow
	secrets Secrets
	// saml runs the saml kind's sign-ins (WithSAML), fetchMetadata gets
	// their identity providers' metadata, and acsPerAddress bounds the
	// answers posted to an ACS.
	saml          SAMLFlow
	fetchMetadata MetadataFetcher
	acsPerAddress identity.Limiter
	// logoutsPerAddress and logoutsPerProvider bound the back-channel
	// logouts (WithLogoutLimits).
	logoutsPerAddress, logoutsPerProvider identity.Limiter
	// claims are the groups module's claim-managed groups
	// (SetGroupClaims); nil changes no group.
	claims GroupClaims
	// pictures takes Google's picture as the avatar (WithPictures).
	pictures Pictures
	// logger hears what an operator must fix, such as a provider whose
	// keys cannot be fetched, keyWarnings bounding those warnings per
	// provider (WithLogger); a nil logger logs nothing.
	logger      *slog.Logger
	keyWarnings identity.Limiter
}

// Option changes how a Service is built.
type Option func(*Service)

// WithFlow runs single sign-on through flow, client secrets sealed by
// secrets; without it no provider can be signed in with.
func WithFlow(flow Flow, secrets Secrets) Option {
	return func(s *Service) { s.flow, s.secrets = flow, secrets }
}

// WithLogger logs what an operator must fix to logger, such as a
// back-channel logout answered 503 because the provider's keys could not
// be fetched; keyWarnings bounds those warnings per provider, as every
// logout of the provider, forged ones too, carries the cause while it
// lasts (nil: no bound).
func WithLogger(logger *slog.Logger, keyWarnings identity.Limiter) Option {
	return func(s *Service) { s.logger, s.keyWarnings = logger, keyWarnings }
}

// WithLogoutLimits bounds the back-channel logouts: perAddress per
// provider and client address before the token is checked, perProvider
// per provider for tokens that verified, so forged tokens cannot shut a
// provider out.
func WithLogoutLimits(perAddress, perProvider identity.Limiter) Option {
	return func(s *Service) { s.logoutsPerAddress, s.logoutsPerProvider = perAddress, perProvider }
}

// New runs single sign-on on core's Kernel and store, the core's store
// with the part's port.
func New(core *identity.Service, store Store, opts ...Option) *Service {
	s := &Service{kernel: core.Kernel(), store: store}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func (s *Service) now() time.Time { return s.kernel.Now() }

// arrival is a provider's verified answer on its way to a session: with
// the browser's user agent, and the browser's session it replaces (the
// one when the sign-on started).
type arrival struct {
	SignOnAnswer
	userAgent string
	replaced  identity.Principal
	// fresh: the sign-on asked the provider to authenticate again.
	fresh bool
}

// startSignOnSession starts a session that the provider's back-channel
// logout can end: it remembers the link and the provider's session. It
// ends the session it replaces. It counts as a recent sign-in only when
// the sign-on asked the provider to authenticate again.
func (s *Service) startSignOnSession(ctx context.Context, store Store, user identity.User, link uuid.UUID, a arrival) (identity.SignedIn, error) {
	provider := a.ProviderID
	session := identity.Session{UserAgent: a.userAgent, SignOnProvider: &provider, SignOnLink: &link, SignOnSIDHash: identity.SIDHash(a.SID)}
	if a.fresh {
		session.AuthenticatedAt = new(s.now())
	}
	signedIn, err := sessions.Start(ctx, s.kernel, store, user, session, a.replaced)
	if errors.Is(err, sessions.ErrAccountEnded) {
		return identity.SignedIn{}, identity.ErrSignOnRefused
	}
	return signedIn, err
}
