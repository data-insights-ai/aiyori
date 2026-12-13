// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/auth/oauth2/v2"
	xoauth2 "golang.org/x/oauth2"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// signIn is what a sign-in that waits for the authorization server's
// answer keeps besides rho-kit's state and PKCE verifier: whose
// connection it makes and the endpoints discovery found. It holds no
// secret; the user and browser session that started it are its binding
// (signInBinding).
type signIn struct {
	ServerID      uuid.UUID `json:"server"`
	Side          Side      `json:"side"`
	OwnerID       uuid.UUID `json:"owner,omitzero"`
	Issuer        string    `json:"issuer"`
	IssParameter  bool      `json:"issParameter,omitzero"`
	AuthEndpoint  string    `json:"authEndpoint"`
	TokenEndpoint string    `json:"tokenEndpoint"`
	Revocation    string    `json:"revocation,omitempty"`
	ClientID      string    `json:"clientId"`
	Resource      string    `json:"resource"`
	Scopes        string    `json:"scopes,omitempty"`
	// Builtin signs in at a built-in connector with the installation's
	// app, whose secret the provider gives again at the finish; Accesses
	// are what it asks for, Account the account it preselects.
	Builtin bool `json:"builtin,omitzero"`
	// OwnApp signs in with the person's own app of ClientID, whose
	// secret is opened again at the finish.
	OwnApp   bool     `json:"ownApp,omitzero"`
	Accesses []string `json:"accesses,omitempty"`
	Account  string   `json:"account,omitempty"`
	// ReturnTo is the web app's page the browser goes back to once
	// connected.
	ReturnTo string `json:"returnTo,omitempty"`
}

// newConnector is rho-kit's OAuth client of the connectors' authorization
// servers: the code flow with PKCE S256 and the resource indicator
// (RFC 8707), its pending sign-ins in states for signInTTL, every token
// request through tokenClient (rho-kit's default client when nil), tokens
// refreshed refreshAhead before they end. Its other options are fixed, so
// it fails only without states, at start.
func newConnector(states oauth2.StateStore, tokenClient oauth2.ConnectorOption, now func() time.Time) *oauth2.Connector {
	if now == nil {
		now = time.Now
	}
	opts := []oauth2.ConnectorOption{oauth2.WithConnectorStateTTL(signInTTL), oauth2.WithConnectorRefreshAhead(refreshAhead), oauth2.WithConnectorClock(now)}
	if tokenClient != nil {
		opts = append(opts, tokenClient)
	}
	c, err := oauth2.NewConnector(states, opts...)
	if err != nil {
		panic("connectors: " + err.Error())
	}
	return c
}

// provider is the authorization server si signs in at.
func (si signIn) provider(redirect string) oauth2.Provider {
	var scopes []string
	if si.Scopes != "" {
		scopes = strings.Fields(si.Scopes)
	}
	return oauth2.Provider{
		Issuer: si.Issuer, IssParameter: si.IssParameter, AuthURL: si.AuthEndpoint, TokenURL: si.TokenEndpoint, ClientID: si.ClientID,
		RedirectURL: redirect, Scopes: scopes, Resource: si.Resource,
	}
}

// signInBinding binds a sign-in to the user and browser session that
// started it: an answer brought to another is refused.
func signInBinding(p identity.Principal) string {
	return p.UserID.String() + " " + p.SessionID.String()
}

// SignInStart names the connection to make: a server's, for a side and
// its owner (the channel; the caller for a person's). Of a built-in
// connector it names the accesses to ask for and, to add some to an
// account connected before, that account. ReturnTo is a page of the web
// app (a path) the browser goes back to once connected.
type SignInStart struct {
	ServerID uuid.UUID
	Side     Side
	OwnerID  uuid.UUID
	Accesses []string
	Account  string
	// AppID is one of the person's own apps to connect a built-in
	// connector's account with; zero for the installation's.
	AppID    uuid.UUID
	ReturnTo string
}

// StartSignIn begins a sign-in at the server's authorization server, from
// a browser session: it creates access, so no key starts it (ADR 0009).
// It returns the URL the browser goes to.
func (s *Service) StartSignIn(ctx context.Context, in SignInStart) (string, error) {
	p, err := sessionPrincipal(ctx)
	if err != nil {
		return "", err
	}
	in.OwnerID = sideOwner(p, in.Side, in.OwnerID)
	if err := s.managesSide(ctx, p, in.Side, in.OwnerID); err != nil {
		return "", err
	}
	srv, err := s.store.Server(ctx, in.ServerID)
	if err != nil {
		return "", fmt.Errorf("%w: serverId: no such server in the catalog", ErrInvalidInput)
	}
	if err := checkReturnTo(in.ReturnTo); err != nil {
		return "", err
	}
	if srv.Kind == KindBuiltin {
		return s.startBuiltin(ctx, p, srv, in)
	}
	switch {
	case srv.Auth != AuthOAuth:
		return "", invalidField("serverId", "a server that signs in with OAuth")
	case in.AppID != (uuid.UUID{}):
		return "", invalidField("appId", "left out for a remote server")
	}
	a, err := s.remote.Authorization(ctx, srv.URL)
	if err != nil || a.AuthorizationEndpoint == "" || a.TokenEndpoint == "" {
		return "", failed(ProblemUnavailable)
	}
	clientID := srv.ClientID
	if clientID == "" {
		if !a.MetadataDocuments {
			return "", failed(ProblemNoClient)
		}
		clientID = s.ClientID()
	}
	scopes := srv.Scopes
	if len(scopes) == 0 {
		scopes = a.Scopes
	}
	si := signIn{
		ServerID: srv.ID, Side: in.Side, OwnerID: in.OwnerID, Issuer: a.Issuer, IssParameter: a.IssParameter, AuthEndpoint: a.AuthorizationEndpoint,
		TokenEndpoint: a.TokenEndpoint, Revocation: a.RevocationEndpoint, ClientID: clientID, Resource: a.Resource, Scopes: strings.Join(scopes, " "),
		ReturnTo: in.ReturnTo,
	}
	data, err := json.Marshal(si)
	if err != nil {
		return "", err
	}
	return s.signIns.Start(ctx, oauth2.ConnectStart{Provider: si.provider(s.RedirectURL()), Binding: signInBinding(p), Data: string(data)})
}

// SignInAnswer is what the authorization server sent back to the web
// app's page: the state, and the code or an error, and its issuer.
type SignInAnswer struct {
	State string
	Code  string
	Iss   string
	Error string
}

// Connected is a finished sign-in: the connection, and the page the
// browser goes back to.
type Connected struct {
	Connection
	ReturnTo string
}

// FinishSignIn checks the answer against its sign-in, once, from the
// browser session that started it, exchanges the code and stores the
// tokens sealed. A sign-in another session started, or one answered by
// another issuer than the one asked (RFC 9207), is refused before the
// code goes anywhere: neither a forged link nor a mixed-up authorization
// server connects anything.
func (s *Service) FinishSignIn(ctx context.Context, in SignInAnswer) (Connected, error) {
	p, err := sessionPrincipal(ctx)
	if err != nil {
		return Connected{}, err
	}
	var si signIn
	done, err := s.signIns.Finish(ctx, signInBinding(p), oauth2.Answer{State: in.State, Code: in.Code, Iss: in.Iss, Error: in.Error},
		func(ctx context.Context, data string) (oauth2.Provider, error) {
			if err := json.Unmarshal([]byte(data), &si); err != nil {
				return oauth2.Provider{}, err
			}
			if err := s.managesSide(ctx, p, si.Side, si.OwnerID); err != nil {
				return oauth2.Provider{}, err
			}
			return s.signInProvider(ctx, si)
		})
	if class := oauthFailure(err); class != "" {
		attrs := []any{"class", class}
		switch {
		case errors.Is(err, oauth2.ErrProviderError) && in.Error != "":
			attrs = append(attrs, "providerError", in.Error)
		case errors.Is(err, oauth2.ErrIssuerMismatch):
			attrs = append(attrs, "iss", in.Iss, "expected", si.Issuer, "issParameter", si.IssParameter)
		case errors.Is(err, oauth2.ErrCodeExchange):
			if cause, ok := errors.AsType[*oauth2.ExchangeError](err); ok {
				// status 0: the token endpoint did not answer.
				attrs = append(attrs, "status", cause.Status, "error", cause.Code)
			}
		}
		return Connected{}, s.signInFailed(ctx, si, "oauth2", attrs...)
	}
	if err != nil {
		return Connected{}, err
	}
	var c Connection
	if si.Builtin {
		c, err = s.saveBuiltin(ctx, p, si, done.Token)
	} else {
		c, err = s.saveConnection(ctx, p, si, tokensOf(done.Token))
	}
	return Connected{Connection: c, ReturnTo: si.ReturnTo}, err
}

// tokensOf are the tokens of an OAuth answer, as they are sealed.
func tokensOf(t *xoauth2.Token) Tokens {
	return Tokens{Access: t.AccessToken, Refresh: t.RefreshToken, Expiry: t.Expiry}
}

// oauth are t as rho-kit's Connector refreshes them.
func (t Tokens) oauth() *xoauth2.Token {
	return &xoauth2.Token{AccessToken: t.Access, TokenType: "Bearer", RefreshToken: t.Refresh, Expiry: t.Expiry}
}

func (s *Service) saveConnection(ctx context.Context, p identity.Principal, si signIn, tokens Tokens) (Connection, error) {
	c := Connection{
		ID: uuid.NewV7(), ServerID: si.ServerID, Side: si.Side, OwnerID: si.OwnerID, App: AppOrganization, Issuer: si.Issuer, TokenEndpoint: si.TokenEndpoint,
		RevocationEndpoint: si.Revocation, ClientID: si.ClientID, Resource: si.Resource, Scopes: si.Scopes, ConnectedBy: p.UserID, ConnectedAt: s.now(), Version: 1,
	}
	return s.keep(ctx, c, tokens, s.sealer)
}

// keep seals tokens into c with sealer and stores it in place of the side's
// connection to its server and account; the tokens of the one it
// replaces are revoked when another grant made it.
func (s *Service) keep(ctx context.Context, c Connection, tokens Tokens, sealer tokenBox) (Connection, error) {
	var err error
	if c.Sealed, err = seal(ctx, sealer, c, tokens); err != nil {
		return Connection{}, err
	}
	if !tokens.Expiry.IsZero() {
		c.ExpiresAt = &tokens.Expiry
	}
	topics, err := s.sideTopics(ctx, c.Side, c.OwnerID)
	if err != nil {
		return Connection{}, err
	}
	replaced, err := s.store.ConnectionOf(ctx, c.ServerID, c.Side, c.OwnerID, c.Account)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return Connection{}, err
	}
	// A new grant by the same person, issuer and client supersedes the old
	// one; revoking the old tokens could end the whole grant, the new
	// tokens with it (RFC 7009 allows that, and some servers do it).
	// Another person's sign-in is another grant, so its old tokens are
	// revoked, as are those of another issuer or client.
	var pending []revocation
	if replaced.ID != (uuid.UUID{}) && (replaced.ConnectedBy != c.ConnectedBy || replaced.Issuer != c.Issuer || replaced.ClientID != c.ClientID) {
		pending = s.revocations(ctx, replaced)
	}
	if c.ID, err = s.store.SaveConnection(ctx, c, connectionEvent(c, topics)); err != nil {
		// An app removed while its sign-in finished, an own app or the
		// installation's: nothing keeps a connection with its client, so
		// the new grant, which nobody could refresh or revoke later, goes
		// now.
		if errors.Is(err, ErrAppGone) {
			s.revoke(ctx, s.revocations(ctx, c))
		}
		return Connection{}, err
	}
	details := map[string]string{
		"server": c.ServerID.String(), "side": string(c.Side), "owner": ownerText(c.OwnerID), "issuer": c.Issuer, "scopes": c.Scopes,
	}
	if c.Account != "" { // by its domain, never the address
		details["domain"] = domainOf(c.Account)
	}
	s.record(ctx, audit.ConnectorConnected, "connector-connections/"+c.ID.String(), details)
	s.revoke(ctx, pending)
	c.Sealed = nil
	return c, nil
}

// ConnectionFilter picks the connections to list: a side, and its owner
// (the caller for a person's).
type ConnectionFilter struct {
	Side    Side
	OwnerID *uuid.UUID
}

// Connections lists the connections of a side the caller manages, by
// their server, whom they belong to and when they were made; never their
// tokens. A person sees only their own.
func (s *Service) Connections(ctx context.Context, f ConnectionFilter) ([]Connection, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var owners []uuid.UUID
	switch {
	case f.Side == SidePerson:
		owners = []uuid.UUID{p.UserID}
	case f.Side == SideChannel && f.OwnerID == nil:
		err = forbiddenUnless(p.ActsAsAdmin())
	case f.Side == SideChannel:
		owners = []uuid.UUID{*f.OwnerID}
		err = s.managesSide(ctx, p, f.Side, *f.OwnerID)
	default:
		err = s.managesSide(ctx, p, f.Side, uuid.UUID{})
	}
	if err != nil {
		return nil, err
	}
	all, err := s.store.Connections(ctx, f.Side, owners)
	for i := range all {
		all[i].Sealed = nil
		all[i].Granted = s.granted(ctx, all[i])
	}
	return all, err
}

// Disconnect removes a connection the caller manages; runs of its side
// can no longer use its server.
func (s *Service) Disconnect(ctx context.Context, id uuid.UUID) error {
	p, err := principal(ctx)
	if err != nil {
		return err
	}
	c, err := s.store.Connection(ctx, id)
	if err != nil {
		return err
	}
	if err := s.managesSide(ctx, p, c.Side, c.OwnerID); err != nil {
		return hidden(err)
	}
	topics, err := s.sideTopics(ctx, c.Side, c.OwnerID)
	if err != nil {
		return err
	}
	pending := s.revocations(ctx, c)
	if err := s.store.DeleteConnection(ctx, id, connectionEvent(c, topics)); err != nil {
		return err
	}
	s.record(ctx, audit.ConnectorDisconnected, "connector-connections/"+id.String(), map[string]string{
		"server": c.ServerID.String(), "side": string(c.Side), "owner": ownerText(c.OwnerID),
	})
	s.revoke(ctx, pending)
	return nil
}

func connectionEvent(c Connection, topics []string) Event {
	return Event{Type: ConnectionUpdated, ID: c.ID, Scope: string(c.Side), OwnerID: c.OwnerID, Topics: topics}
}

// sessionPrincipal is the caller of a browser session: a sign-in creates
// access, which no key may (ADR 0009).
func sessionPrincipal(ctx context.Context) (identity.Principal, error) {
	p, err := principal(ctx)
	if err != nil {
		return p, err
	}
	if p.ViaKey() || p.SessionID == (uuid.UUID{}) {
		return p, ErrForbidden
	}
	return p, nil
}

// sideOwner is the owner a side names: none for the organization, the
// caller for a person.
func sideOwner(p identity.Principal, side Side, owner uuid.UUID) uuid.UUID {
	switch side {
	case SideOrganization:
		return uuid.UUID{}
	case SidePerson:
		return p.UserID
	}
	return owner
}
