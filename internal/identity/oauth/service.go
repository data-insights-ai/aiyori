// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package oauth is Aiyori as the OAuth 2.1 authorization server of its
// MCP endpoint (docs/explanation/mcp-oauth.md). The protocol is
// rho-kit's auth/oauth2/server; this part is Aiyori's side of it: the
// clients an admin registers in advance, the workspace's mcpOAuth gate,
// consent and the grant it makes, ending grants, and a connected tool
// reading for its owner when asked. A grant is a key of the person's own
// service account (identity.APIKey with ClientID), so every rule of ADR
// 0009 holds for it; authenticating its access token stays in the root
// (identity.Service.AuthenticateGrant).
package oauth

import (
	"context"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/auth/oauth2/server/v2"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
)

// The part's times and bounds; the protocol's are the kit's defaults.
const (
	// RequestLifetime is how long an authorization request waits for
	// consent.
	RequestLifetime = 10 * time.Minute
	// CodeLifetime is how long an approved request's code waits for its
	// exchange: the client redeems it at once, so a copied code is useful
	// for a minute at most, well below RFC 6749's ceiling of ten.
	CodeLifetime = time.Minute
	// OwnerRequestLifetime is how long a tool's request to read for its
	// owner waits for the owner; OwnerRequestReading how long a yes for one
	// request lasts, and MentionReading how long the owner's message lets
	// the tool read at most (docs/explanation/mcp-oauth.md: one message, 15 minutes).
	OwnerRequestLifetime = 24 * time.Hour
	OwnerRequestReading  = time.Hour
	MentionReading       = 15 * time.Minute
	// OwnerAccessKept is how long a tool's request or its owner's message
	// offer stays once it no longer lets the tool read (ADR 0016).
	OwnerAccessKept = 24 * time.Hour
	// MaxWaitingOwnerRequests bounds a grant's requests waiting for its
	// owner.
	MaxWaitingOwnerRequests = 5
	// clientSecretPrefix starts a confidential client's secret.
	clientSecretPrefix = "aiyori_ocs_" //nolint:gosec // G101: a secret's prefix, no credential
)

// The protocol endpoints under the API (core.yaml x-endpoints), and the
// well-known paths of the discovery documents (RFC 8414, RFC 9728) at the
// site's root; the protected resource's carries the resource's path too,
// and the bare one answers the same for clients that do not append it.
const (
	TokenPath            = "/api/v1/oauth/token" //nolint:gosec // a path, no credential
	RegistrationPath     = "/api/v1/oauth/register"
	RevocationPath       = "/api/v1/oauth/revoke"
	ServerMetadataPath   = "/.well-known/oauth-authorization-server"
	ResourceMetadataPath = "/.well-known/oauth-protected-resource"
	// documentation is the handbook's page on connecting over MCP.
	documentation = "/docs/how-to/build-an-agent#connect-over-mcp"
)

// Request is an authorization request on its way through consent, then
// its code: the kit's server.AuthorizationRequest kept server-side, so
// the browser carries only its id.
type Request struct {
	ID       uuid.UUID
	ClientID string
	// UserID is the person whose browser started it; only they consent.
	UserID      uuid.UUID
	RedirectURI string
	// Scopes are what the client asked for; empty when it named none.
	Scopes        []string
	State         string
	CodeChallenge string
	CreatedAt     time.Time
	ExpiresAt     time.Time
	// KeyID and CodeHash are set by the approval, with ExpiresAt then the
	// code's end; UsedAt by the exchange.
	KeyID    *uuid.UUID
	CodeHash []byte
	UsedAt   *time.Time
}

// Store is identity's store with the part's tables.
// internal/identity/postgres implements it.
type Store interface {
	serviceaccounts.Store
	// SaveOAuthClient keeps a client read from its metadata document or
	// registered by itself; a metadata client read again is updated.
	SaveOAuthClient(ctx context.Context, c identity.OAuthClient) error
	// InsertOAuthClient keeps a client an admin registered in advance.
	InsertOAuthClient(ctx context.Context, c identity.OAuthClient) error
	// UpdateRegisteredOAuthClient changes its name and redirect URIs;
	// ErrNotFound for none.
	UpdateRegisteredOAuthClient(ctx context.Context, c identity.OAuthClient) error
	// DeleteRegisteredOAuthClient marks it deleted at at; ErrNotFound for
	// none.
	DeleteRegisteredOAuthClient(ctx context.Context, id string, at time.Time) error
	// RegisteredOAuthClients are those not deleted, oldest first.
	RegisteredOAuthClients(ctx context.Context) ([]identity.OAuthClient, error)
	// RevokeGrantsOfClient ends a client's live grants and returns them
	// (their ID and UserID).
	RevokeGrantsOfClient(ctx context.Context, id string, at time.Time) ([]identity.APIKey, error)
	MarkOAuthClientGranted(ctx context.Context, id string, at time.Time) error
	// DeleteUnclaimedOAuthClients deletes the clients not registered in
	// advance that nobody granted, created by before, and says how many.
	DeleteUnclaimedOAuthClients(ctx context.Context, before time.Time) (int64, error)

	InsertOAuthRequest(ctx context.Context, r Request) error
	OAuthRequestByID(ctx context.Context, id uuid.UUID) (Request, error)
	// ApproveOAuthRequest gives an open request its grant and code, which
	// expires at codeExpires; ErrNotFound when it is approved, used or
	// over at now.
	ApproveOAuthRequest(ctx context.Context, id, keyID uuid.UUID, codeHash []byte, codeExpires, now time.Time) error
	// DeleteOAuthRequest deletes a request without a code; ErrNotFound
	// otherwise.
	DeleteOAuthRequest(ctx context.Context, id uuid.UUID) error
	// OAuthRequestByCode is the request of a code, locked in a
	// transaction.
	OAuthRequestByCode(ctx context.Context, hash []byte) (Request, error)
	// UseOAuthRequest marks a code used; ErrNotFound when it was.
	UseOAuthRequest(ctx context.Context, id uuid.UUID, at time.Time) error
	DeleteExpiredOAuthRequests(ctx context.Context, now time.Time) (int64, error)

	InsertOAuthToken(ctx context.Context, t identity.OAuthToken) error
	InsertOAuthRefreshFamily(ctx context.Context, f identity.OAuthRefreshFamily) error
	// OAuthRefreshFamilyByHash is a family by the hash of its family part;
	// ErrNotFound for none.
	OAuthRefreshFamilyByHash(ctx context.Context, hash []byte) (identity.OAuthRefreshFamily, error)
	// RotateOAuthRefreshFamily moves a family on while current is its
	// current token: current becomes the previous token, used at at, with
	// the sealed successor, and next becomes the current one. ErrNotFound
	// when the family is gone or another rotation moved it.
	RotateOAuthRefreshFamily(ctx context.Context, hash, current []byte, at time.Time, next, successor []byte) error
	// ClearOAuthRefreshPrevious drops the previous token and its sealed
	// answer of the families rotated before before.
	ClearOAuthRefreshPrevious(ctx context.Context, before time.Time) (int64, error)
	// DeleteExpiredOAuthRefreshFamilies deletes the families over at now
	// and returns the grant of each.
	DeleteExpiredOAuthRefreshFamilies(ctx context.Context, now time.Time) ([]uuid.UUID, error)
	// DeleteExpiredOAuthTokens deletes the access tokens over at now and
	// returns how many.
	DeleteExpiredOAuthTokens(ctx context.Context, now time.Time) (int64, error)

	// GrantsOfClientByOwner are a client's live grants to the service
	// accounts owner owns.
	GrantsOfClientByOwner(ctx context.Context, clientID string, owner uuid.UUID, now time.Time) ([]identity.APIKey, error)
	// SetGrantScopes replaces a live grant's scopes; ErrNotFound for none.
	SetGrantScopes(ctx context.Context, keyID uuid.UUID, scopes []string) error
	// SetGrantOwnerMessageYes keeps the owner's choice at consent;
	// ErrNotFound for no live grant.
	SetGrantOwnerMessageYes(ctx context.Context, keyID uuid.UUID, yes bool) error
	// RevokeGrant ends a live grant and returns it; ErrNotFound for none.
	RevokeGrant(ctx context.Context, keyID uuid.UUID, at time.Time) (identity.APIKey, error)

	InsertOwnerAccess(ctx context.Context, a identity.OwnerAccess) error
	OwnerAccessByID(ctx context.Context, id uuid.UUID) (identity.OwnerAccess, error)
	// MoveOwnerAccess writes a's state, scopes, channels, reason and times
	// if it is still in state from and was made after after; ErrNotFound
	// otherwise.
	MoveOwnerAccess(ctx context.Context, a identity.OwnerAccess, from identity.OwnerAccessState, after time.Time) error
	// OfferedOwnerAccess is what the owner's message messageID offered the
	// grant keyID, made after after; ErrNotFound for none.
	OfferedOwnerAccess(ctx context.Context, keyID, messageID uuid.UUID, after time.Time) (identity.OwnerAccess, error)
	// WaitingOwnerAccess counts a grant's requests waiting since after.
	WaitingOwnerAccess(ctx context.Context, keyID uuid.UUID, after time.Time) (int, error)
	// WaitingOwnerAccessOf are the requests waiting for owner since after,
	// newest first.
	WaitingOwnerAccessOf(ctx context.Context, owner uuid.UUID, after time.Time) ([]identity.OwnerAccess, error)
	// EndOwnerAccessOfKey ends what is offered, waiting or granted for a
	// grant.
	EndOwnerAccessOfKey(ctx context.Context, keyID uuid.UUID, at time.Time) error
	// EndMentionAccess ends what owner's messages in channelID offered or
	// opened for the grants keys.
	EndMentionAccess(ctx context.Context, keys []uuid.UUID, channelID, owner uuid.UUID, at time.Time) error
	// DeleteOverOwnerAccess deletes what lets no tool read for its owner
	// since before: offered or waiting made then, refused, ended or
	// granted until then.
	DeleteOverOwnerAccess(ctx context.Context, before time.Time) (int64, error)
	// LiveGrantsOfUser are the ids of an account's live grants.
	LiveGrantsOfUser(ctx context.Context, userID uuid.UUID, now time.Time) ([]uuid.UUID, error)
}

// Service is Aiyori's side of the authorization server.
type Service struct {
	kernel   identity.Kernel
	store    Store
	accounts *serviceaccounts.Service
	server   *server.Server
	// documents is the kit's option that reads Client ID Metadata
	// Documents through the egress guard; nil: they are not read.
	documents server.Option
	// registrationsPerPrefix and registrationsInAll bound Dynamic Client
	// Registration; nil: no bound.
	registrationsPerPrefix, registrationsInAll identity.Limiter
	// ownerRequests bounds a grant's requests that mail its owner, per
	// day; nil: no bound.
	ownerRequests identity.Limiter
	// registered counts the registrations, for the metric and its alert.
	registered func()
}

// Option changes how a Service is built.
type Option func(*Service)

// WithMetadataDocuments reads Client ID Metadata Documents with read,
// server.WithMetadataDocuments on the egress guard's client (ADR 0013):
// a part reaches no network itself. Without it clients sign in only when
// registered in advance or by Dynamic Client Registration.
func WithMetadataDocuments(read server.Option) Option {
	return func(s *Service) { s.documents = read }
}

// WithRegistrationLimits bounds Dynamic Client Registration: perPrefix
// per client prefix (identity.ClientKey), inAll from every address.
func WithRegistrationLimits(perPrefix, inAll identity.Limiter) Option {
	return func(s *Service) { s.registrationsPerPrefix, s.registrationsInAll = perPrefix, inAll }
}

// WithOwnerRequestLimit bounds how many requests that wait for the owner,
// each mailed, a grant makes: perGrant is keyed by the grant (a day's
// worth, so refusing a request does not let the tool mail again at once).
func WithOwnerRequestLimit(perGrant identity.Limiter) Option {
	return func(s *Service) { s.ownerRequests = perGrant }
}

// WithRegistered runs count after each registration (a metric).
func WithRegistered(count func()) Option { return func(s *Service) { s.registered = count } }

// New is the authorization server on core's Kernel and store; it fails on
// a public URL the protocol cannot use.
func New(core *identity.Service, store Store, opts ...Option) (*Service, error) {
	s := &Service{kernel: core.Kernel(), store: store, accounts: serviceaccounts.New(core, store), registered: func() {}}
	for _, opt := range opts {
		opt(s)
	}
	base := strings.TrimSuffix(s.Issuer(), "/")
	kitOpts := []server.Option{
		server.WithClock(s.kernel.Now), server.WithRandom(s.kernel.Random()), server.WithClientGate(s.gate),
		server.WithEvents(s.event),
	}
	if s.documents != nil {
		kitOpts = append(kitOpts, s.documents)
	}
	srv, err := server.New(server.Config{
		Issuer: s.Issuer(), Resource: s.Resource(),
		AuthorizationEndpoint: base + "/connect", TokenEndpoint: base + TokenPath, RevocationEndpoint: base + RevocationPath,
		RegistrationEndpoint: base + RegistrationPath, Scopes: s.kernel.Settings().GrantableScopes(),
		ResourceName: "Aiyori MCP", Documentation: base + documentation,
		AccessPrefix: identity.AccessTokenPrefix, RefreshPrefix: identity.RefreshTokenPrefix,
		CodePrefix: identity.AuthorizationCodePrefix, ClientSecretPrefix: clientSecretPrefix,
		CodeLifetime: CodeLifetime,
	}, protocol{s}, protocol{s}, kitOpts...)
	if err != nil {
		return nil, fmt.Errorf("oauth: %w", err)
	}
	s.server = srv
	return s, nil
}

// Server is the protocol, for the HTTP adapter's endpoints.
func (s *Service) Server() *server.Server { return s.server }

// Issuer is the authorization server's issuer: the public URL's origin.
func (s *Service) Issuer() string {
	u := *s.kernel.Settings().PublicURL
	u.Path, u.RawQuery, u.Fragment = "", "", ""
	return u.String()
}

// Resource is the one protected resource, the MCP endpoint.
func (s *Service) Resource() string { return identity.MCPResource(s.kernel.Settings().PublicURL) }

// expired reports whether t is over at now.
func expired(t, now time.Time) bool { return !now.Before(t) }
