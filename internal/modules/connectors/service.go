// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/url"
	"slices"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/auth/oauth2/v2"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// ErrNoSkills is a server that does not declare the Skills extension.
var ErrNoSkills = errors.New("connectors: the server offers no skills")

// signInTTL is how long a sign-in waits for the authorization server.
const signInTTL = 10 * time.Minute

// Service manages the catalog (admins; everyone signed in reads it), the
// connectors (whoever manages their scope, as for skills) and the
// connections (the organization's admins, a channel's owners and admins,
// a person only their own). The api runs it; it seals the remote servers'
// tokens, which only the work role opens (it revokes them too, revoke.go),
// and seals and opens the built-in connectors', which the api uses.
type Service struct {
	store Store
	// sealer seals the remote servers' tokens to the work role and opens
	// none (ADR 0005); builtinTokens seals and opens the built-in
	// connectors' under SECRETS_KEK.
	sealer, builtinTokens tokenBox
	// secrets seals the client secrets of people's own apps and the
	// installation's; nil lets nobody sign in to a built-in connector.
	secrets Sealer
	remote  Remote
	signIns *oauth2.Connector
	scopes  Scopes
	admins  Admins
	audit   Audit
	queue   Queue
	public  *url.URL
	now     func() time.Time
	// revokeTimeout bounds the revocations of one change.
	revokeTimeout time.Duration
	demo          bool
	// tokens keeps the built-in connectors' connections fresh, with their
	// app's secret.
	tokens keeper
	// builtins are the built-in connectors the modules provide (Provide).
	builtins map[string]Builtin
	// log names why a sign-in failed, which the person sees only as
	// ProblemSignIn.
	log *slog.Logger
	// background runs a task once the api runs (Ports.Background).
	background func(name string, task func(context.Context) error)
}

// Ports are the ports a Service works on; Now is time.Now when nil.
// PublicURL is the web app's, where the authorization server sends the
// browser back and where Aiyori's client ID metadata document is.
type Ports struct {
	Store Store
	// Sealer seals the remote servers' tokens with the AI keys' public
	// key, which only the work role's private key opens.
	Sealer Sealer
	// BuiltinTokens seals and opens the built-in connectors' tokens, which
	// the api uses itself, under SECRETS_KEK.
	BuiltinTokens Sealer
	// Secrets seals the client secrets of people's own apps and the
	// installation's under SECRETS_KEK; nil lets nobody sign in to a
	// built-in connector.
	Secrets Sealer
	Remote  Remote
	// States keeps the sign-ins that wait for the authorization server's
	// answer: rho-kit's auth/oauth2/redis store in the api.
	States oauth2.StateStore
	// TokenClient sends the token requests:
	// oauth2.WithConnectorHTTPClient of the egress guard's connectors
	// client (ADR 0013).
	TokenClient oauth2.ConnectorOption
	// Scopes are the assistant module's (Late); nobody manages a scope
	// when nil.
	Scopes    Scopes
	Admins    Admins
	Audit     Audit
	Queue     Queue
	PublicURL *url.URL
	Now       func() time.Time
	// RevokeTimeout bounds the revocations of one change; 10 seconds
	// when zero.
	RevokeTimeout time.Duration
	// Demo is demo mode (DEMO_MODE): no server joins the catalog, so no
	// visitor's data reaches another server.
	Demo bool
	// Background runs a task once the api runs (module.Core.Background):
	// the writes of the built-in connectors' catalog entries (Provide).
	// Nil writes none.
	Background func(name string, task func(context.Context) error)
	// Logger is slog.Default() when nil.
	Logger *slog.Logger
}

// NewService returns the service on its ports.
func NewService(p Ports) *Service {
	if p.Now == nil {
		p.Now = time.Now
	}
	if p.RevokeTimeout == 0 {
		p.RevokeTimeout = revokeTimeout
	}
	if p.Scopes == nil {
		p.Scopes = unbound{}
	}
	signIns := newConnector(p.States, p.TokenClient, p.Now)
	return &Service{
		store: p.Store, sealer: remoteTokens(p.Sealer), builtinTokens: builtinTokenBox(p.BuiltinTokens), secrets: p.Secrets, remote: p.Remote, signIns: signIns,
		scopes: p.Scopes, admins: p.Admins, audit: p.Audit,
		queue: p.Queue, public: p.PublicURL, now: p.Now, revokeTimeout: p.RevokeTimeout, demo: p.Demo,
		tokens:   keeper{store: p.Store, sealer: builtinTokenBox(p.BuiltinTokens), tokens: signIns, now: p.Now, renewAfter: renewBuiltinEvery},
		builtins: map[string]Builtin{}, background: p.Background, log: cmp.Or(p.Logger, slog.Default()),
	}
}

// RedirectURL is where an authorization server sends the browser back:
// the web app's page that finishes the sign-in.
func (s *Service) RedirectURL() string { return s.public.JoinPath("connectors", "callback").String() }

// ClientID is the URL of Aiyori's client ID metadata document, which is
// its client ID at authorization servers that take one.
func (s *Service) ClientID() string {
	return s.public.JoinPath("api", "v1", "connector-client").String()
}

// ClientMetadata is that document: a public client that signs in with
// PKCE and returns to RedirectURL.
func (s *Service) ClientMetadata() map[string]any {
	return map[string]any{
		"client_id": s.ClientID(), "client_name": "Aiyori", "redirect_uris": []string{s.RedirectURL()},
		"grant_types": []string{"authorization_code", "refresh_token"}, "response_types": []string{"code"},
		"token_endpoint_auth_method": "none",
	}
}

func principal(ctx context.Context) (identity.Principal, error) { return identity.PrincipalFrom(ctx) }

func forbiddenUnless(ok bool) error {
	if ok {
		return nil
	}
	return ErrForbidden
}

// hidden turns a refusal of something the caller may not manage into
// ErrNotFound, so ids reveal nothing.
func hidden(err error) error {
	if errors.Is(err, ErrForbidden) || errors.Is(err, ErrInvalidInput) {
		return ErrNotFound
	}
	return err
}

// managesSide checks that p may connect or disconnect side's connection:
// an admin the organization's, whoever manages a channel's connectors its
// own, a person only theirs.
func (s *Service) managesSide(ctx context.Context, p identity.Principal, side Side, owner uuid.UUID) error {
	switch side {
	case SideOrganization:
		return forbiddenUnless(p.ActsAsAdmin())
	case SideChannel:
		return s.scopes.Manages(ctx, p, ScopeChannel, owner)
	case SidePerson:
		return forbiddenUnless(owner == p.UserID)
	default:
		return invalidField("side", "organization, channel or person")
	}
}

// sideTopics are who hears of a connection's change: the admins for the
// organization's, a channel's owners and admins, the person for theirs.
func (s *Service) sideTopics(ctx context.Context, side Side, owner uuid.UUID) ([]string, error) {
	switch side {
	case SideChannel:
		return s.scopes.Audience(ctx, ScopeChannel, owner)
	case SidePerson:
		return []string{chat.UserTopic(owner)}, nil
	}
	admins, err := s.admins.AdminIDs(ctx)
	if err != nil {
		return nil, err
	}
	var topics []string
	for _, id := range admins {
		topics = append(topics, chat.UserTopic(id))
	}
	slices.Sort(topics)
	return topics, nil
}

// record notes a change by identifiers and names, never a token.
func (s *Service) record(ctx context.Context, action audit.Action, target string, details map[string]string) {
	if s.audit == nil {
		return
	}
	p, _ := identity.PrincipalFrom(ctx) // none for a heard event or a handover: Aiyori acted
	s.audit.Record(ctx, audit.Entry{Action: action, Target: target, Actor: p.UserID, KeyID: p.KeyID, Details: details})
}

func ownerText(owner uuid.UUID) string {
	if owner == (uuid.UUID{}) {
		return "organization"
	}
	return owner.String()
}
