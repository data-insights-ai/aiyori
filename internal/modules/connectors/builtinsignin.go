// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"uuid"

	"github.com/bds421/rho-kit/auth/oauth2/v2"
	xoauth2 "golang.org/x/oauth2"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// maxReturnTo bounds the page a sign-in returns to.
const maxReturnTo = 512

// checkReturnTo wants a page of the web app: a path, never another
// origin, so a sign-in cannot send the browser elsewhere.
func checkReturnTo(to string) error {
	if to == "" {
		return nil
	}
	if len(to) > maxReturnTo || !strings.HasPrefix(to, "/") || strings.HasPrefix(to, "//") || strings.ContainsAny(to, "\\\r\n\t") {
		return invalidField("returnTo", fmt.Sprintf("a path of the web app of at most %d characters", maxReturnTo))
	}
	return nil
}

// startBuiltin begins connecting the caller's account at a built-in
// connector the organization has on, with the installation's app or one
// of the caller's own (in.AppID) while the admin lets people use them: their
// own side alone, a run never reaching another person's account. It asks
// for the accesses named, of those the catalog offers, and for the
// account's address, which tells a person's accounts apart; naming an
// account of theirs adds accesses to it.
func (s *Service) startBuiltin(ctx context.Context, p identity.Principal, srv Server, in SignInStart) (string, error) {
	b, err := s.builtinOf(srv)
	switch {
	case err != nil:
		return "", failed(ProblemUnavailable)
	case !srv.Enabled:
		return "", failed(ProblemDisabled)
	case in.Side != SidePerson:
		return "", invalidField("side", "person for a built-in connector")
	case slices.ContainsFunc(in.Accesses, func(a string) bool { return !slices.Contains(srv.Accesses, a) }):
		return "", invalidField("accesses", "accesses the catalog offers: "+strings.Join(srv.Accesses, ", "))
	}
	in.Account = AccountAddress(in.Account)
	if in.Account != "" {
		if _, err := s.store.ConnectionOf(ctx, srv.ID, SidePerson, p.UserID, in.Account); err != nil {
			return "", invalidField("account", "an account you connected")
		}
	}
	si := signIn{
		ServerID: srv.ID, Side: SidePerson, OwnerID: p.UserID, Builtin: true, Accesses: accessList(in.Accesses), Account: in.Account, ReturnTo: in.ReturnTo,
	}
	client, err := s.signInClient(ctx, p, srv, in.AppID)
	if err != nil {
		return "", err
	}
	si.OwnApp = client.Own
	app, err := b.App(ctx, s.RedirectURL(), si.Accesses, si.Account, client)
	if err != nil {
		return "", failed(ProblemNoClient)
	}
	si.Issuer, si.IssParameter, si.AuthEndpoint, si.TokenEndpoint = app.Provider.Issuer, app.Provider.IssParameter, app.Provider.AuthURL, app.Provider.TokenURL
	si.Revocation, si.ClientID, si.Scopes = app.Revocation, app.Provider.ClientID, strings.Join(app.Provider.Scopes, " ")
	data, err := json.Marshal(si)
	if err != nil {
		return "", err
	}
	return s.signIns.Start(ctx, oauth2.ConnectStart{Provider: app.Provider, Binding: signInBinding(p), Data: string(data)})
}

// signInProvider is the authorization server a sign-in finishes at: a
// built-in connector's app as its provider gives it now, with its secret,
// which the pending sign-in never holds; it must be the client the
// sign-in started with.
func (s *Service) signInProvider(ctx context.Context, si signIn) (oauth2.Provider, error) {
	if !si.Builtin {
		return si.provider(s.RedirectURL()), nil
	}
	b, srv, err := s.builtinFor(ctx, si.ServerID)
	if err != nil {
		return oauth2.Provider{}, err
	}
	client, err := s.connectionClient(ctx, srv, Connection{App: appOf(si), OwnerID: si.OwnerID, ServerID: si.ServerID, ClientID: si.ClientID})
	if err != nil {
		return oauth2.Provider{}, s.signInFailed(ctx, si, "client", "error", err.Error())
	}
	app, err := b.App(ctx, s.RedirectURL(), si.Accesses, si.Account, client)
	switch {
	case err != nil:
		return oauth2.Provider{}, s.signInFailed(ctx, si, "app", "error", err.Error())
	case app.Provider.ClientID != si.ClientID:
		return oauth2.Provider{}, s.signInFailed(ctx, si, "clientId")
	case app.Provider.TokenURL != si.TokenEndpoint:
		return oauth2.Provider{}, s.signInFailed(ctx, si, "tokenEndpoint", "started", si.TokenEndpoint, "now", app.Provider.TokenURL)
	}
	return app.Provider, nil
}

// signInClient is the client of the caller's own app id at srv, the
// installation's for a zero id: ProblemNoClient while nobody set it up.
func (s *Service) signInClient(ctx context.Context, p identity.Principal, srv Server, id uuid.UUID) (BuiltinClient, error) {
	if id == (uuid.UUID{}) {
		return s.installationClient(ctx, srv.ID)
	}
	if _, err := s.ownAppsServer(ctx, srv.ID); err != nil {
		return BuiltinClient{}, err
	}
	a, err := s.ownApp(ctx, p, id)
	if err != nil || a.ServerID != srv.ID {
		return BuiltinClient{}, invalidField("appId", "one of your own apps for this connector")
	}
	return s.clientOf(ctx, p.UserID, srv.ID, a.ClientID)
}

// appOf is whose app a sign-in used.
func appOf(si signIn) App {
	if si.OwnApp {
		return AppOwn
	}
	return AppOrganization
}

// builtinFor is the provider and entry of a built-in server by id, on
// while it is on.
func (s *Service) builtinFor(ctx context.Context, serverID uuid.UUID) (Builtin, Server, error) {
	srv, err := s.store.Server(ctx, serverID)
	if err != nil {
		return nil, Server{}, err
	}
	b, err := s.builtinOf(srv)
	if err != nil {
		return nil, Server{}, err
	}
	if !srv.Enabled {
		return nil, Server{}, failed(ProblemDisabled)
	}
	return b, srv, nil
}

// saveBuiltin stores a built-in connector's sign-in as the person's
// connection to the account the provider confirmed. It may use what the
// person had it use before and what they asked for now, as far as the
// grant holds it: a person who let Aiyori no longer use an access keeps
// it off when they add another.
func (s *Service) saveBuiltin(ctx context.Context, p identity.Principal, si signIn, t *xoauth2.Token) (Connection, error) {
	b, srv, err := s.builtinFor(ctx, si.ServerID)
	if err != nil {
		return Connection{}, err
	}
	acct, err := b.Account(t, si.ClientID)
	account := AccountAddress(acct.Address)
	switch {
	case err != nil:
		return Connection{}, s.signInFailed(ctx, si, "account", "error", err.Error())
	case account == "" || acct.Subject == "":
		return Connection{}, s.signInFailed(ctx, si, "account", "address", account != "", "subject", acct.Subject != "")
	}
	scope, _ := t.Extra("scope").(string)
	before, err := s.store.ConnectionOf(ctx, srv.ID, SidePerson, p.UserID, account)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return Connection{}, err
	}
	granted := b.Granted(scope)
	wanted := append(slices.Clone(before.Accesses), si.Accesses...)
	c := Connection{
		ID: uuid.NewV7(), ServerID: srv.ID, Side: SidePerson, OwnerID: p.UserID, Account: account, Subject: acct.Subject, App: appOf(si),
		Accesses: accessList(slices.DeleteFunc(wanted, func(a string) bool { return !slices.Contains(granted, a) })),
		Issuer:   si.Issuer, TokenEndpoint: si.TokenEndpoint, RevocationEndpoint: si.Revocation, ClientID: si.ClientID, Scopes: scope,
		ConnectedBy: p.UserID, ConnectedAt: s.now(), Version: 1,
	}
	c, err = s.keep(ctx, c, tokensOf(t), s.builtinTokens)
	c.Granted = granted
	return c, err
}

// UpdateConnection sets what a built-in connector's connection may be
// used for, of what its grant holds; more needs a new sign-in. Taking an
// access away is anyone's who manages it, an API key's too; giving one
// back needs a browser session, as connecting does (ADR 0009).
func (s *Service) UpdateConnection(ctx context.Context, id uuid.UUID, accesses []string) (Connection, error) {
	p, err := principal(ctx)
	if err != nil {
		return Connection{}, err
	}
	c, err := s.store.Connection(ctx, id)
	if err != nil {
		return Connection{}, err
	}
	if err := s.managesSide(ctx, p, c.Side, c.OwnerID); err != nil {
		return Connection{}, hidden(err)
	}
	srv, err := s.store.Server(ctx, c.ServerID)
	if err != nil {
		return Connection{}, err
	}
	b, err := s.builtinOf(srv)
	if err != nil {
		return Connection{}, invalidField("connectionId", "a connection to a built-in connector")
	}
	granted := b.Granted(c.Scopes)
	accesses = accessList(accesses)
	switch {
	case !hasAll(granted, accesses):
		return Connection{}, invalidField("accesses", "accesses the account granted: "+strings.Join(granted, ", ")+"; sign in again to grant more")
	case !hasAll(c.Accesses, accesses) && (p.ViaKey() || p.SessionID == (uuid.UUID{})):
		return Connection{}, fmt.Errorf("%w: giving an access back needs a browser session", ErrForbidden)
	}
	topics, err := s.sideTopics(ctx, c.Side, c.OwnerID)
	if err != nil {
		return Connection{}, err
	}
	if err := s.store.SetConnectionAccesses(ctx, id, accesses, connectionEvent(c, topics)); err != nil {
		return Connection{}, err
	}
	s.record(ctx, audit.ConnectorAccessesChanged, "connector-connections/"+id.String(), map[string]string{
		"server": c.ServerID.String(), "accesses": strings.Join(accesses, " "), "domain": domainOf(c.Account),
	})
	c.Accesses, c.Granted, c.Sealed = accesses, granted, nil
	return c, nil
}

// domainOf is an address's domain, which the audit names instead of it.
func domainOf(account string) string {
	_, domain, _ := strings.Cut(account, "@")
	return domain
}
