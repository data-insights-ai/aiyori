// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"uuid"

	xoauth2 "golang.org/x/oauth2"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/googleapi"
)

// googleConnections are the people's Google connections as this module
// uses them (google.Connections), on the connectors module's service.
type googleConnections struct{ c *connectors.Service }

// Of implements google.Connections.
func (c googleConnections) Of(ctx context.Context, person uuid.UUID) ([]google.Connection, error) {
	list, err := c.c.AccountsOf(ctx, builtinName, person)
	out := make([]google.Connection, len(list))
	for i, a := range list {
		out[i] = google.Connection{
			ID: a.ID, UserID: a.PersonID, Account: a.Account, Scopes: a.Scopes, CreatedAt: a.ConnectedAt, Access: accessesOf(a.Accesses),
		}
	}
	return out, err
}

// Token implements google.Connections.
func (c googleConnections) Token(ctx context.Context, conn google.Connection) (string, error) {
	token, err := c.c.AccessToken(ctx, conn.ID)
	if errors.Is(err, connectors.ErrNotConnected) {
		return "", google.ErrGrantRefused
	}
	return token, err
}

// Renew implements google.Connections.
func (c googleConnections) Renew(ctx context.Context) error {
	return c.c.RenewAccounts(ctx, builtinName)
}

func accessesOf(list []string) []google.Access {
	out := make([]google.Access, 0, len(list))
	for _, a := range list {
		out = append(out, google.Access(a))
	}
	return out
}

// builtinName is Google's name as the connectors module's built-in
// connector, under which the connections are kept.
const builtinName = google.ModuleName

// asked are the scopes the other modules ask every sign-in for
// (google.Service.AlsoAsked).
type asked interface {
	AlsoAsked(ctx context.Context, installation bool) ([]string, error)
}

// toolCaller calls one of the module's assistant tools; module.ErrUnknownTool
// for a tool it does not have.
type toolCaller interface {
	Call(ctx context.Context, at module.AssistantToolContext, name string, input jsontext.Value) (module.ToolResult, error)
}

// builtin is Google as the connectors module's built-in connector
// (connectors.Builtin): Google's OAuth app of a client, the accesses of a
// grant's scopes, the account of its ID token, and the calendar, Drive,
// documents and mail tools, one spec each.
type builtin struct {
	asked  asked
	google *googleapi.Client
	tools  []toolCaller
}

// builtinID is Google's catalog entry's id, which the connections
// reference: the one its first migration wrote (connectors 00003).
var builtinID = uuid.MustParse("0193f2a0-0000-7000-8000-00000000600e")

// Entry implements connectors.Builtin: Google with the accesses a person
// may grant, each asking Google for its scopes (googleapi).
func (b builtin) Entry() connectors.BuiltinEntry {
	accesses := make([]string, len(google.Accesses))
	for i, a := range google.Accesses {
		accesses[i] = string(a)
	}
	return connectors.BuiltinEntry{
		ID: builtinID, Name: builtinName, Title: "Google", Description: "Your Google Calendar, Drive, Docs, Sheets, Slides and Gmail.",
		Accesses: accesses,
	}
}

// App implements connectors.Builtin: Google's authorization server with
// the client, asking for the accesses, the account's address, and what
// the other modules ask for with that client (calls, and their
// transcripts with the installation's); account preselects that account
// at Google (login_hint).
func (b builtin) App(ctx context.Context, redirect string, accesses []string, account string, client connectors.BuiltinClient) (connectors.BuiltinApp, error) {
	extra, err := b.asked.AlsoAsked(ctx, !client.Own)
	if err != nil {
		return connectors.BuiltinApp{}, err
	}
	p := b.google.OAuth(googleapi.Credentials{ClientID: client.ID, ClientSecret: client.Secret}, redirect, extra, accessesOf(accesses)...)
	if account != "" { // OAuth makes the parameters anew on each call
		p.AuthParams.Set("login_hint", account)
	}
	return connectors.BuiltinApp{Provider: p, Revocation: b.google.RevocationURL()}, nil
}

// Granted implements connectors.Builtin.
func (b builtin) Granted(scopes string) []string {
	var out []string
	for _, a := range b.google.Granted(scopes) {
		out = append(out, string(a))
	}
	return out
}

// Account implements connectors.Builtin.
func (b builtin) Account(t *xoauth2.Token, clientID string) (connectors.BuiltinAccount, error) {
	a, err := b.google.Account(t, clientID)
	return connectors.BuiltinAccount{Address: a.Address, Subject: a.Subject}, err
}

// Tools implements connectors.Builtin: the specs the MCP server shares
// (google.AssistantToolSpecs), in a fixed order (google.ToolOrder), each
// with its access.
func (b builtin) Tools() []connectors.BuiltinTool {
	out := make([]connectors.BuiltinTool, len(google.ToolOrder))
	for i, n := range google.ToolOrder {
		out[i] = connectors.BuiltinTool{AssistantTool: google.AssistantToolSpecs[n], Access: string(google.ToolAccess[n])}
	}
	return out
}

// Groups implements connectors.Builtin.
func (b builtin) Groups() []module.ToolGroup { return google.ToolGroups }

// Call implements connectors.Builtin: the part whose tool it is.
func (b builtin) Call(ctx context.Context, at module.AssistantToolContext, name string, input jsontext.Value) (module.ToolResult, error) {
	for _, t := range b.tools {
		res, err := t.Call(ctx, at, name, input)
		if !errors.Is(err, module.ErrUnknownTool) {
			return res, err
		}
	}
	return module.ToolResult{}, module.ErrUnknownTool
}

// Recipients implements module.AssistantRecipients: the part whose tool
// it is, when it names whom a call reaches.
func (b builtin) Recipients(ctx context.Context, at module.AssistantToolContext, name string, input jsontext.Value) ([]string, error) {
	for _, t := range b.tools {
		r, ok := t.(module.AssistantRecipients)
		if !ok {
			continue
		}
		out, err := r.Recipients(ctx, at, name, input)
		if !errors.Is(err, module.ErrUnknownTool) {
			return out, err
		}
	}
	return nil, module.ErrUnknownTool
}

var (
	_ google.Connections         = googleConnections{}
	_ connectors.Builtin         = builtin{}
	_ module.AssistantRecipients = builtin{}
	_ asked                      = (*google.Service)(nil)
)
