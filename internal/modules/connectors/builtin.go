// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/auth/oauth2/v2"
	xoauth2 "golang.org/x/oauth2"

	"github.com/data-insights-ai/aiyori/internal/module"
)

// Builtin is a provider compiled into Aiyori (KindBuiltin) that a module
// offers (Service.Provide): the google module's Google. Its catalog
// entry is its Entry, which the api writes at its start; a person connects one or more accounts to it with
// the installation's OAuth app (InstallationApp) or one of their own
// (OwnApp), and its tools act with those connections in the api, where
// the app's secret and the provider's code are.
type Builtin interface {
	// Entry is its catalog entry, which the code that provides it is the
	// one source of (Service.Provide).
	Entry() BuiltinEntry
	// App is the OAuth app of client at the provider, returning to
	// redirect, asking for accesses besides what the account granted
	// before and for the address of the account, preselecting account
	// when it is not empty.
	App(ctx context.Context, redirect string, accesses []string, account string, client BuiltinClient) (BuiltinApp, error)
	// Granted are the accesses a grant's scopes (the token answer's
	// scope) hold.
	Granted(scopes string) []string
	// Account is the account a token answer of clientID is for, as the
	// provider confirmed it (Google's ID token).
	Account(t *xoauth2.Token, clientID string) (BuiltinAccount, error)
	// Tools are its tools' specs, each with the access it needs.
	Tools() []BuiltinTool
	// Groups word its tools' groups for an assistant's model.
	Groups() []module.ToolGroup
	// Call calls one for the person who asked; the input's account (an
	// address of theirs, BuiltinAccountInput) picks the connection, their
	// first one that holds the access when it is empty. The result names
	// the account it read.
	Call(ctx context.Context, at module.AssistantToolContext, name string, input jsontext.Value) (module.ToolResult, error)
}

// BuiltinApp is a built-in connector's OAuth app: its authorization
// server with the client, its secret, the redirect and the scopes to ask
// for, and where its tokens are revoked (RFC 7009).
type BuiltinApp struct {
	Provider   oauth2.Provider
	Revocation string
}

// BuiltinAccount is an account at a built-in connector's provider: the
// address a person knows it by, and the provider's stable id of it
// (OpenID Connect's subject), which stays when the address changes.
type BuiltinAccount struct {
	Address string
	Subject string
}

// AccountAddress is an account's address as a connection stores it and
// every input naming one is matched against: trimmed and lower case, as
// providers treat addresses (Google's ID token, a person typing it, a
// Gmail link's authuser).
func AccountAddress(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// BuiltinTool is a built-in connector's tool: its one spec, which
// assistants and Aiyori's MCP server share, and the access a connection
// must hold for it.
type BuiltinTool struct {
	module.AssistantTool
	Access string
}

// BuiltinAccountInput is the input every built-in tool takes to pick the
// account it reads.
const BuiltinAccountInput = "account"

// BuiltinTools are the built-in connectors' tools for the asking person's
// runs (module.AssistantTools), which the assistant module lists and
// calls in the api.
func (s *Service) BuiltinTools() module.AssistantTools { return builtinTools{s} }

type builtinTools struct{ s *Service }

// Tools implements module.AssistantTools: of each built-in connector the
// organization has on and set up (its app), the tools whose access one of the asking person's
// accounts holds, taking the account to use (BuiltinAccountInput); the
// groups none of them holds are missing as not connected, every group of
// one that is off as disabled, each group in the words of the connector
// that provides it. A run never uses another person's connection, in a
// channel neither.
func (t builtinTools) Tools(ctx context.Context, at module.AssistantToolContext) (module.ToolOffer, error) {
	var out module.ToolOffer
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(t.s.builtins)) {
		b := t.s.builtins[name]
		offer, err := t.offer(ctx, b, at.PersonID)
		out.Groups = append(out.Groups, groupsAt(b.Groups(), connectorOf(offer))...)
		if err != nil {
			errs = append(errs, fmt.Errorf("built-in connector %s: %w", name, err))
			for _, g := range groupsOf(b.Tools()) {
				out.Missing = append(out.Missing, module.MissingTools{Group: g, Reason: module.MissingFailed})
			}
			continue
		}
		out.Tools = append(out.Tools, offer.Tools...)
		out.Missing = append(out.Missing, offer.Missing...)
	}
	return out, errors.Join(errs...)
}

func (t builtinTools) offer(ctx context.Context, b Builtin, person uuid.UUID) (module.ToolOffer, error) {
	srv, err := t.s.builtinServer(ctx, b.Entry().Name)
	if errors.Is(err, ErrNotFound) || err == nil && !srv.Enabled {
		return missing(b.Tools(), srv.ID, module.MissingDisabled), nil
	}
	if err != nil {
		return module.ToolOffer{}, err
	}
	conns, err := t.s.personConnections(ctx, srv, person)
	if err != nil {
		return module.ToolOffer{}, err
	}
	// Without the installation's app only the accounts connected with
	// the people's own apps act.
	installed, err := t.s.hasInstallationApp(ctx, srv.ID)
	if err != nil {
		return module.ToolOffer{}, err
	}
	if !installed {
		conns = slices.DeleteFunc(conns, func(c Connection) bool { return c.App != AppOwn })
		if len(conns) == 0 {
			return missing(b.Tools(), srv.ID, module.MissingDisabled), nil
		}
	}
	var out module.ToolOffer
	var lacking []BuiltinTool
	for _, tool := range b.Tools() {
		accounts := accountsHolding(conns, tool.Access)
		if len(accounts) == 0 {
			lacking = append(lacking, tool)
			continue
		}
		offered := withAccounts(tool.AssistantTool, accounts)
		offered.Connector = srv.ID
		out.Tools = append(out.Tools, offered)
	}
	for _, g := range groupsOf(lacking) {
		if !slices.ContainsFunc(out.Tools, func(o module.AssistantTool) bool { return o.Group == g }) {
			out.Missing = append(out.Missing, module.MissingTools{Group: g, Reason: module.MissingNotConnected, Connector: srv.ID})
		}
	}
	return out, nil
}

// missing is every group of tools of the catalog entry server (zero when
// it has none) as missing for reason.
func missing(tools []BuiltinTool, server uuid.UUID, reason module.MissingReason) module.ToolOffer {
	var out module.ToolOffer
	for _, g := range groupsOf(tools) {
		out.Missing = append(out.Missing, module.MissingTools{Group: g, Reason: reason, Connector: server})
	}
	return out
}

// groupsOf are the tools' groups, each once, in their order.
func groupsOf(tools []BuiltinTool) []string {
	var out []string
	for _, t := range tools {
		if !slices.Contains(out, t.Group) {
			out = append(out, t.Group)
		}
	}
	return out
}

// accountsHolding are the accounts of the connections that hold access,
// in the order they were connected.
func accountsHolding(conns []Connection, access string) []string {
	var out []string
	for _, c := range conns {
		if slices.Contains(c.Accesses, access) {
			out = append(out, c.Account)
		}
	}
	return out
}

// withAccounts is t with its account input naming the accounts it may
// read, the first by default, so the model picks the one the person
// means. The spec's schema is shared, so it is copied, never changed.
func withAccounts(t module.AssistantTool, accounts []string) module.AssistantTool {
	schema := maps.Clone(t.Schema)
	props, _ := schema["properties"].(map[string]any)
	props = maps.Clone(props)
	if props == nil {
		props = map[string]any{}
	}
	props[BuiltinAccountInput] = map[string]any{
		"type": "string", "enum": accounts,
		"description": "The account to use: one of the person's connected accounts. Left out, " + accounts[0] + ".",
	}
	schema["properties"] = props
	t.Schema = schema
	t.Accounts = accounts
	return t
}

// Call implements module.AssistantTools: the provider whose tool it is
// calls it as the run's person. The api lists the run's tools again
// before each call, so a connector turned off or a connection removed
// since is not used.
func (t builtinTools) Call(ctx context.Context, at module.AssistantToolContext, name string, input jsontext.Value) (module.ToolResult, error) {
	for _, b := range t.s.builtins {
		if slices.ContainsFunc(b.Tools(), func(tool BuiltinTool) bool { return tool.Name == name }) {
			return b.Call(ctx, at, name, input)
		}
	}
	return module.ToolResult{}, module.ErrUnknownTool
}

// personConnections are a person's connections to a built-in entry,
// in the order they were made, those of own apps while the admin lets
// people use them.
func (s *Service) personConnections(ctx context.Context, srv Server, person uuid.UUID) ([]Connection, error) {
	all, err := s.store.Connections(ctx, SidePerson, []uuid.UUID{person})
	if err != nil {
		return nil, err
	}
	return usable(srv, slices.DeleteFunc(all, func(c Connection) bool { return c.ServerID != srv.ID })), nil
}

// AccountConnection is a person's connection to a built-in connector as
// the module that provides it uses it: the account, what it may be used
// for and the scopes its grant holds; never its tokens.
type AccountConnection struct {
	ID          uuid.UUID
	PersonID    uuid.UUID
	Account     string
	Accesses    []string
	Scopes      string
	ConnectedAt time.Time
}

// AccountsOf lists person's connections to the built-in connector name,
// oldest first; none while the organization has it off. It checks no
// caller: the module that provides the connector asks it for the person
// it acts for.
func (s *Service) AccountsOf(ctx context.Context, name string, person uuid.UUID) ([]AccountConnection, error) {
	srv, err := s.builtinServer(ctx, name)
	if errors.Is(err, ErrNotFound) || err == nil && !srv.Enabled {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	conns, err := s.personConnections(ctx, srv, person)
	out := make([]AccountConnection, len(conns))
	for i, c := range conns {
		out[i] = AccountConnection{ID: c.ID, PersonID: c.OwnerID, Account: c.Account, Accesses: c.Accesses, Scopes: c.Scopes, ConnectedAt: c.ConnectedAt}
	}
	return out, err
}

// AccessToken is a fresh access token of a person's connection to a
// built-in connector, refreshed with the app it signed in with (the
// installation's or the person's own) under the connection's lock; ErrNotConnected when it is gone or the provider
// refused it, so the person connects again. It checks no caller, as
// AccountsOf.
func (s *Service) AccessToken(ctx context.Context, connectionID uuid.UUID) (string, error) {
	c, err := s.store.Connection(ctx, connectionID)
	if errors.Is(err, ErrNotFound) {
		return "", ErrNotConnected
	}
	if err != nil {
		return "", err
	}
	srv, err := s.store.Server(ctx, c.ServerID)
	if err != nil {
		return "", err
	}
	b, err := s.builtinOf(srv)
	if err != nil {
		return "", err
	}
	client, err := s.connectionClient(ctx, srv, c)
	if err != nil {
		return "", err
	}
	app, err := b.App(ctx, s.RedirectURL(), nil, "", client)
	if err != nil {
		return "", err
	}
	p := app.Provider
	p.Issuer, p.TokenURL = cmp.Or(c.Issuer, p.Issuer), cmp.Or(c.TokenEndpoint, p.TokenURL)
	tokens, err := s.tokens.fresh(ctx, &c, p)
	return tokens.Access, err
}

// hasAll tells whether have holds every one of want.
func hasAll(have, want []string) bool {
	return !slices.ContainsFunc(want, func(w string) bool { return !slices.Contains(have, w) })
}

// accessList is a sorted set of accesses.
func accessList(list []string) []string {
	out := slices.Clone(list)
	slices.Sort(out)
	return slices.Compact(out)
}

// granted are the accesses c's grant holds, of a built-in connector's
// connection; nil for a remote server's.
func (s *Service) granted(ctx context.Context, c Connection) []string {
	srv, err := s.store.Server(ctx, c.ServerID)
	if err != nil {
		return nil
	}
	b, err := s.builtinOf(srv)
	if err != nil {
		return nil
	}
	return b.Granted(c.Scopes)
}

// Recipients implements module.AssistantRecipients: the built-in
// connector whose tool it is names whom its call reaches, when it can.
func (t builtinTools) Recipients(ctx context.Context, at module.AssistantToolContext, name string, input jsontext.Value) ([]string, error) {
	for _, b := range t.s.builtins {
		r, ok := b.(module.AssistantRecipients)
		if ok && slices.ContainsFunc(b.Tools(), func(tool BuiltinTool) bool { return tool.Name == name }) {
			return r.Recipients(ctx, at, name, input)
		}
	}
	return nil, module.ErrUnknownTool
}

// connectorOf is the catalog entry an offer's tools or missing groups are
// of; zero when it names none.
func connectorOf(offer module.ToolOffer) uuid.UUID {
	switch {
	case len(offer.Tools) > 0:
		return offer.Tools[0].Connector
	case len(offer.Missing) > 0:
		return offer.Missing[0].Connector
	}
	return uuid.UUID{}
}

// groupsAt are a built-in connector's groups at its catalog entry.
func groupsAt(groups []module.ToolGroup, connector uuid.UUID) []module.ToolGroup {
	out := slices.Clone(groups)
	for i := range out {
		out[i].Connector = connector
	}
	return out
}
