// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/auth/oauth2/v2"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/connectorstest"
)

// scopes lets admins manage everything, a channel's managers their
// channel and a person their own assistants.
type scopes struct {
	managers   map[uuid.UUID]uuid.UUID
	assistants owners
}

func (s scopes) Manages(_ context.Context, p identity.Principal, scope connectors.Scope, owner uuid.UUID) error {
	switch {
	case p.ActsAsAdmin(), scope == connectors.ScopePerson && owner == p.UserID, scope == connectors.ScopeChannel && s.managers[owner] == p.UserID,
		scope == connectors.ScopeAssistant && s.assistants[owner] != nil && *s.assistants[owner] == p.UserID:
		return nil
	}
	return connectors.ErrForbidden
}

func (scopes) Audience(_ context.Context, _ connectors.Scope, owner uuid.UUID) ([]string, error) {
	return []string{chat.ChannelTopic(owner)}, nil
}

func (s scopes) OwnerOf(_ context.Context, id uuid.UUID) (*uuid.UUID, error) {
	owner, ok := s.assistants[id]
	if !ok {
		return nil, connectors.ErrNotFound
	}
	return owner, nil
}

type admins []uuid.UUID

func (a admins) AdminIDs(context.Context) ([]uuid.UUID, error) { return a, nil }

// world is the connectors service and runtime on in-memory ports, with a
// catalog entry "drive" that signs in with OAuth.
type world struct {
	t       *testing.T
	store   *connectorstest.Connectors
	remote  *connectorstest.Remote
	audit   *audittest.Recorder
	service *connectors.Service
	runtime *connectors.Runtime
	queue   *imports
	now     time.Time
	admin   context.Context
	ada     context.Context
	adaID   uuid.UUID
	channel uuid.UUID
	server  connectors.Server
	// assistants are the assistants' owners.
	assistants owners
	// app is the own app connectGoogle signs in with; zero for the
	// installation's.
	app uuid.UUID
	// log is what the service logged.
	log *bytes.Buffer
	// builtins are the built-in connectors the modules provide (provide).
	builtins []connectors.Builtin
}

// provide adds a module's built-in connector, as module.Core.Builtins
// hands it on, and writes the catalog entries as the api's start does.
func (w *world) provide(b connectors.Builtin) {
	w.builtins = append(w.builtins, b)
	w.service.PutEntries(w.t.Context())
}

func session(role identity.Role) (context.Context, uuid.UUID) {
	id := uuid.NewV7()
	return identity.WithPrincipal(context.Background(), identity.Principal{UserID: id, Role: role, SessionID: uuid.NewV7()}), id
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{
		t: t, store: connectorstest.NewConnectors(), audit: &audittest.Recorder{}, now: time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC),
		channel: uuid.NewV7(), assistants: owners{}, log: &bytes.Buffer{}, queue: &imports{},
	}
	w.remote = &connectorstest.Remote{
		Auth: connectors.Authorization{
			Issuer: "https://auth.example", AuthorizationEndpoint: "https://auth.example/authorize", TokenEndpoint: "https://auth.example/token",
			Resource: "https://drive.example/mcp", Scopes: []string{"files.read"}, IssParameter: true, MetadataDocuments: true,
		},
		ToolList: []connectors.RemoteTool{{Name: "search", ReadOnly: true}, {Name: "send"}, {Name: "bad name!"}},
	}
	var adminID uuid.UUID
	w.admin, adminID = session(identity.RoleAdmin)
	w.ada, w.adaID = session(identity.RoleMember)
	public, _ := url.Parse("https://chat.example")
	w.service = connectors.NewService(connectors.Ports{
		Store: w.store, Sealer: connectorstest.Sealer{}, BuiltinTokens: connectorstest.Sealer{Key: "secrets:"},
		Secrets: connectorstest.Sealer{Key: "secrets:"}, Remote: w.remote,
		States: oauth2.NewMemoryStateStore(), TokenClient: w.remote.TokenClient(),
		Scopes: w.scopes(), Admins: admins{adminID}, Audit: w.audit,
		Queue: w.queue, PublicURL: public, Now: func() time.Time { return w.now }, RevokeTimeout: 100 * time.Millisecond,
		Logger:   slog.New(slog.NewTextHandler(w.log, nil)),
		Builtins: func() []connectors.Builtin { return w.builtins },
	})
	w.runtime = connectors.NewRuntime(w.store, connectorstest.Sealer{}, w.remote, w.remote, w.remote.TokenClient(), func() time.Time { return w.now })
	var err error
	if w.server, err = w.service.CreateServer(w.admin, connectors.NewServer{
		Name: "drive", Title: "Drive", URL: "https://drive.example/mcp", Auth: connectors.AuthOAuth,
	}); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *world) scopes() scopes {
	return scopes{managers: map[uuid.UUID]uuid.UUID{w.channel: w.adaID}, assistants: w.assistants}
}

// imports is the work role's queue: the imports, the revocations of
// remote servers' tokens and the calls enqueued.
type imports struct {
	queued  []uuid.UUID
	revokes []connectors.Connection
	calls   []uuid.UUID
}

func (q *imports) EnqueueCall(_ context.Context, id uuid.UUID, _ string) error {
	q.calls = append(q.calls, id)
	return nil
}

func (q *imports) EnqueueRevoke(_ context.Context, c connectors.Connection) error {
	q.revokes = append(q.revokes, c)
	return nil
}

func (q *imports) EnqueueImport(_ context.Context, id, _, _ uuid.UUID) error {
	q.queued = append(q.queued, id)
	return nil
}

func (w *world) bind(ctx context.Context, scope connectors.Scope, owner uuid.UUID) connectors.Connector {
	w.t.Helper()
	c, err := w.service.Create(ctx, connectors.NewConnector{ServerID: w.server.ID, Scope: scope, OwnerID: owner})
	if err != nil {
		w.t.Fatal(err)
	}
	return c
}

// start begins a sign-in as ctx's caller and returns its state.
func (w *world) start(ctx context.Context, side connectors.Side, owner uuid.UUID) (string, error) {
	to, err := w.service.StartSignIn(ctx, connectors.SignInStart{ServerID: w.server.ID, Side: side, OwnerID: owner})
	if err != nil {
		return "", err
	}
	u, err := url.Parse(to)
	if err != nil {
		w.t.Fatal(err)
	}
	return u.Query().Get("state"), nil
}

func (w *world) connect(ctx context.Context, side connectors.Side, owner uuid.UUID, tokens connectors.Tokens) connectors.Connection {
	w.t.Helper()
	w.remote.Tokens = tokens
	state, err := w.start(ctx, side, owner)
	if err != nil {
		w.t.Fatal(err)
	}
	c, err := w.service.FinishSignIn(ctx, connectors.SignInAnswer{State: state, Code: "code", Iss: w.remote.Auth.Issuer})
	if err != nil {
		w.t.Fatal(err)
	}
	return c.Connection
}

func problem(err error) connectors.Problem {
	if f, ok := errors.AsType[*connectors.Failed](err); ok {
		return f.Problem
	}
	return ""
}

func TestOnlyAdminsKeepTheCatalog(t *testing.T) {
	w := newWorld(t)
	_, err := w.service.CreateServer(w.ada, connectors.NewServer{Name: "mail", Title: "Mail", URL: "https://mail.example/mcp", Auth: connectors.AuthNone})
	if !errors.Is(err, connectors.ErrForbidden) {
		t.Errorf("a member added a server: %v", err)
	}
	for name, in := range map[string]connectors.NewServer{
		"plain http": {Name: "mail", Title: "Mail", URL: "http://mail.example/mcp", Auth: connectors.AuthNone},
		"bad name":   {Name: "Mail Server", Title: "Mail", URL: "https://mail.example/mcp", Auth: connectors.AuthNone},
		"taken":      {Name: "drive", Title: "Drive", URL: "https://other.example/mcp", Auth: connectors.AuthNone},
	} {
		if _, err := w.service.CreateServer(w.admin, in); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if list, err := w.service.Servers(w.ada); err != nil || len(list) != 1 {
		t.Errorf("servers %+v: %v", list, err)
	}
	if err := w.service.DeleteServer(w.ada, w.server.ID); !errors.Is(err, connectors.ErrForbidden) {
		t.Errorf("a member deleted a server: %v", err)
	}
}

// The admin who adds a server sees it as it is stored: on, and with
// its own apps.
func TestANewServerIsAnsweredAsStored(t *testing.T) {
	w := newWorld(t)
	stored, err := w.store.Server(t.Context(), w.server.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !w.server.Enabled || !w.server.OwnApps || w.server.Enabled != stored.Enabled || w.server.OwnApps != stored.OwnApps {
		t.Errorf("answered %+v, stored %+v", w.server, stored)
	}
}

func TestWhoBindsAConnector(t *testing.T) {
	w := newWorld(t)
	_, err := w.service.Create(w.ada, connectors.NewConnector{ServerID: w.server.ID, Scope: connectors.ScopeOrganization})
	if !errors.Is(err, connectors.ErrForbidden) {
		t.Errorf("a member bound the organization: %v", err)
	}
	w.bind(w.ada, connectors.ScopeChannel, w.channel)
	own := w.bind(w.ada, connectors.ScopePerson, uuid.UUID{})
	if own.OwnerID != w.adaID {
		t.Errorf("a person's connector %+v", own)
	}
	_, err = w.service.Create(w.ada, connectors.NewConnector{ServerID: w.server.ID, Scope: connectors.ScopeChannel, OwnerID: w.channel})
	if !errors.Is(err, connectors.ErrConflict) {
		t.Errorf("bound twice: %v", err)
	}
	other, _ := session(identity.RoleMember)
	if err := w.service.Delete(other, own.ID); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("another person deleted ada's connector: %v", err)
	}
}

// A sign-in is the code flow with PKCE and the resource, from the
// session that started it, answered by the issuer asked. Each refusal is
// logged with its cause, never with the state or the code.
func TestASignInIsCheckedAgainstWhoStartedItAndTheIssuer(t *testing.T) {
	w := newWorld(t)
	if _, err := w.start(viaKey(w.ada), connectors.SidePerson, uuid.UUID{}); !errors.Is(err, connectors.ErrForbidden) {
		t.Errorf("a key started a sign-in: %v", err)
	}
	if _, err := w.start(w.ada, connectors.SideOrganization, uuid.UUID{}); !errors.Is(err, connectors.ErrForbidden) {
		t.Errorf("a member connected the organization: %v", err)
	}
	other := identity.WithPrincipal(context.Background(), identity.Principal{UserID: w.adaID, Role: identity.RoleMember, SessionID: uuid.NewV7()})
	for name, c := range map[string]struct {
		answer func(state string) (context.Context, connectors.SignInAnswer)
		logged string
	}{
		"another session": {func(s string) (context.Context, connectors.SignInAnswer) {
			return other, connectors.SignInAnswer{State: s, Code: "code", Iss: "https://auth.example"}
		}, "class=stateMismatch"},
		"another issuer": {func(s string) (context.Context, connectors.SignInAnswer) {
			return w.ada, connectors.SignInAnswer{State: s, Code: "code", Iss: "https://evil.example"}
		}, "class=issuerMismatch iss=https://evil.example expected=https://auth.example issParameter=true"},
		"no issuer": {func(s string) (context.Context, connectors.SignInAnswer) {
			return w.ada, connectors.SignInAnswer{State: s, Code: "code"}
		}, "class=issuerMismatch iss=\"\" expected=https://auth.example"},
		"refused": {func(s string) (context.Context, connectors.SignInAnswer) {
			return w.ada, connectors.SignInAnswer{State: s, Error: "access_denied", Iss: "https://auth.example"}
		}, "class=providerError providerError=access_denied"},
		"unknown state": {func(string) (context.Context, connectors.SignInAnswer) {
			return w.ada, connectors.SignInAnswer{State: "forged", Code: "code", Iss: "https://auth.example"}
		}, "class=stateNotFound"},
	} {
		state, err := w.start(w.ada, connectors.SidePerson, uuid.UUID{})
		if err != nil {
			t.Fatal(err)
		}
		w.log.Reset()
		ctx, in := c.answer(state)
		if _, err := w.service.FinishSignIn(ctx, in); problem(err) != connectors.ProblemSignIn {
			t.Errorf("%s: %v", name, err)
		}
		got := w.log.String()
		if !strings.Contains(got, "connector sign-in failed\" check=oauth2") || !strings.Contains(got, c.logged) ||
			strings.Contains(got, state) || strings.Contains(got, "code") {
			t.Errorf("%s logged %s", name, got)
		}
	}
	if len(w.remote.Exchanged) != 0 {
		t.Errorf("exchanged %+v", w.remote.Exchanged)
	}
	w.remote.Auth.MetadataDocuments = false
	if _, err := w.start(w.ada, connectors.SidePerson, uuid.UUID{}); problem(err) != connectors.ProblemNoClient {
		t.Errorf("no client: %v", err)
	}
}

// A refused code exchange is logged with the token endpoint's status and
// error value, so a used code (invalid_grant) can be told from a wrong
// secret (invalid_client); an endpoint that does not answer logs status
// 0. Neither the code, the state nor what else the endpoint said is
// logged.
func TestARefusedCodeExchangeLogsItsCause(t *testing.T) {
	w := newWorld(t)
	for name, c := range map[string]struct {
		refuse func()
		logged string
	}{
		"a used code": {func() { w.remote.RefuseExchange = "invalid_grant" }, "class=codeExchange status=400 error=invalid_grant"},
		"no answer":   {func() { w.remote.BeforeExchange = func() { w.remote.Err = errors.New("connection refused") } }, "class=codeExchange status=0 error=\"\""},
	} {
		c.refuse()
		state, err := w.start(w.ada, connectors.SidePerson, uuid.UUID{})
		if err != nil {
			t.Fatal(err)
		}
		w.log.Reset()
		_, err = w.service.FinishSignIn(w.ada, connectors.SignInAnswer{State: state, Code: "the-code", Iss: "https://auth.example"})
		if problem(err) != connectors.ProblemSignIn {
			t.Errorf("%s: %v", name, err)
		}
		got := w.log.String()
		if !strings.Contains(got, c.logged) || strings.Contains(got, state) || strings.Contains(got, "the-code") || strings.Contains(got, "secret-detail") {
			t.Errorf("%s logged %s", name, got)
		}
		w.remote.RefuseExchange, w.remote.BeforeExchange, w.remote.Err = "", nil, nil
	}
}

func viaKey(ctx context.Context) context.Context {
	p, _ := identity.PrincipalFrom(ctx)
	p.SessionID, p.KeyID = uuid.UUID{}, uuid.NewV7()
	return identity.WithPrincipal(ctx, p)
}

// Tokens are stored sealed to their connection and never listed.
func TestTokensAreSealedAndNeverListed(t *testing.T) {
	w := newWorld(t)
	c := w.connect(w.ada, connectors.SidePerson, uuid.UUID{}, connectors.Tokens{Access: "secret-access", Refresh: "secret-refresh"})
	if c.Sealed != nil || c.OwnerID != w.adaID || c.Scopes != "files.read" {
		t.Errorf("connection %+v", c)
	}
	stored, _ := w.store.Connection(t.Context(), c.ID)
	if len(stored.Sealed) == 0 || string(stored.Sealed) == "secret-access" {
		t.Errorf("stored %q", stored.Sealed)
	}
	list, err := w.service.Connections(w.ada, connectors.ConnectionFilter{Side: connectors.SidePerson})
	if err != nil || len(list) != 1 || list[0].Sealed != nil {
		t.Errorf("connections %+v: %v", list, err)
	}
	bob, _ := session(identity.RoleMember)
	if list, _ := w.service.Connections(bob, connectors.ConnectionFilter{Side: connectors.SidePerson}); len(list) != 0 {
		t.Errorf("bob sees %+v", list)
	}
	if err := w.service.Disconnect(bob, c.ID); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("bob disconnected ada: %v", err)
	}
	if err := w.service.Disconnect(w.ada, c.ID); err != nil {
		t.Fatal(err)
	}
}

// toolsOf are the tools of an offer.
func toolsOf(o connectors.Offer, err error) ([]connectors.Tool, error) {
	return o.Tools, err
}

func names(tools []connectors.Tool) []string {
	var out []string
	for _, t := range tools {
		out = append(out, t.Name)
	}
	return out
}

// Credentials follow the trigger: a channel run signs in with the
// channel's connection, never a person's; a personal run only with the
// person's own.
func TestCredentialsFollowTheTrigger(t *testing.T) {
	w := newWorld(t)
	w.bind(w.admin, connectors.ScopeOrganization, uuid.UUID{})
	channelRun := connectors.Run{AssistantID: uuid.NewV7(), ChannelID: w.channel}
	personalRun := connectors.Run{AssistantID: channelRun.AssistantID, PersonID: w.adaID}
	w.connect(w.ada, connectors.SidePerson, uuid.UUID{}, connectors.Tokens{Access: "ada"})
	if tools, err := toolsOf(w.runtime.Tools(t.Context(), channelRun)); err != nil || len(tools) != 0 {
		t.Errorf("a channel run got a person's connection: %v %v", names(tools), err)
	}
	// The channel run learns that its side is not connected, by the
	// server's title.
	if o, _ := w.runtime.Tools(t.Context(), channelRun); len(o.Missing) != 1 || !o.Missing[0].NotConnected || o.Missing[0].Title != w.server.Title {
		t.Errorf("the channel run misses %+v", o.Missing)
	}
	tools, err := toolsOf(w.runtime.Tools(t.Context(), personalRun))
	if err != nil || !slices.Equal(names(tools), []string{"drive__search", "drive__send"}) || tools[0].Writes || !tools[1].Writes {
		t.Fatalf("tools %+v: %v", tools, err)
	}
	if res, err := w.runtime.Call(t.Context(), personalRun, tools[0], nil, false); err != nil || res.Side != "person" {
		t.Errorf("call %+v: %v", res, err)
	}

	w.connect(w.admin, connectors.SideOrganization, uuid.UUID{}, connectors.Tokens{Access: "org"})
	w.connect(w.ada, connectors.SideChannel, w.channel, connectors.Tokens{Access: "channel"})
	for run, want := range map[*connectors.Run]string{&channelRun: "channel", &personalRun: "ada"} {
		if _, err := w.runtime.Call(t.Context(), *run, tools[0], nil, false); err != nil {
			t.Fatal(err)
		}
		called := w.remote.Called()
		if got := called[len(called)-1].Token; got != want {
			t.Errorf("run %+v signed in with %q, want %q", *run, got, want)
		}
	}
}

// A token that ends within a minute is refreshed once and stored sealed.
func TestATokenAboutToEndIsRefreshed(t *testing.T) {
	w := newWorld(t)
	w.bind(w.ada, connectors.ScopePerson, uuid.UUID{})
	c := w.connect(w.ada, connectors.SidePerson, uuid.UUID{}, connectors.Tokens{Access: "old", Refresh: "r", Expiry: w.now.Add(30 * time.Second)})
	run := connectors.Run{AssistantID: uuid.NewV7(), PersonID: w.adaID}
	if _, err := toolsOf(w.runtime.Tools(t.Context(), run)); err != nil {
		t.Fatal(err)
	}
	stored, _ := w.store.Connection(t.Context(), c.ID)
	if w.remote.Refreshed != 1 || stored.Version != 2 || stored.RefreshedAt == nil {
		t.Errorf("refreshed %d, stored %+v", w.remote.Refreshed, stored)
	}
	if f := w.remote.Refreshes[0]; f.Get("refresh_token") != "r" || f.Get("resource") != "https://drive.example/mcp" || f.Get("client_id") != c.ClientID {
		t.Errorf("refresh %v", f)
	}
}

// A sign-in answered after signInTTL is refused, by the clock injected.
func TestALateAnswerIsRefused(t *testing.T) {
	w := newWorld(t)
	state, err := w.start(w.ada, connectors.SidePerson, uuid.UUID{})
	if err != nil {
		t.Fatal(err)
	}
	w.now = w.now.Add(11 * time.Minute)
	_, err = w.service.FinishSignIn(w.ada, connectors.SignInAnswer{State: state, Code: "code", Iss: w.remote.Auth.Issuer})
	if problem(err) != connectors.ProblemSignIn {
		t.Errorf("a late answer: %v", err)
	}
	if len(w.remote.Exchanged) != 0 {
		t.Errorf("exchanged %v", w.remote.Exchanged)
	}
}

// A channel without a connection of its own signs in with the
// organization's only where an admin allowed it for the server: whoever
// owns a channel binds servers to it, and must not reach the
// organization's account that way. The change is the admins' and
// audited.
func TestAChannelUsesTheOrganizationsConnectionOnlyWhereAllowed(t *testing.T) {
	w := newWorld(t)
	private := uuid.NewV7()
	w.bind(w.admin, connectors.ScopeChannel, private)
	w.connect(w.admin, connectors.SideOrganization, uuid.UUID{}, connectors.Tokens{Access: "org"})
	run := connectors.Run{AssistantID: uuid.NewV7(), ChannelID: private}
	tool := connectors.Tool{ServerID: w.server.ID, Remote: "search"}
	if tools, err := toolsOf(w.runtime.Tools(t.Context(), run)); err != nil || len(tools) != 0 {
		t.Errorf("a channel run was offered the organization's connection: %v %v", names(tools), err)
	}
	if _, err := w.runtime.Call(t.Context(), run, tool, nil, false); err == nil || len(w.remote.Called()) != 0 {
		t.Errorf("a channel run called with the organization's connection: %v", err)
	}

	_, err := w.service.UpdateServer(w.ada, w.server.ID, connectors.ServerChange{ChannelsUseOrganization: new(true)})
	if !errors.Is(err, connectors.ErrForbidden) {
		t.Errorf("a member let channels use the organization's connection: %v", err)
	}
	srv, err := w.service.UpdateServer(w.admin, w.server.ID, connectors.ServerChange{ChannelsUseOrganization: new(true)})
	if err != nil || !srv.ChannelsUseOrganization {
		t.Fatalf("server %+v: %v", srv, err)
	}
	if !slices.ContainsFunc(w.audit.Entries(), func(e audit.Entry) bool {
		return e.Action == audit.ConnectorServerUpdated && e.Details["channelsUseOrganization"] == "true"
	}) {
		t.Errorf("the change was not audited")
	}
	if res, err := w.runtime.Call(t.Context(), run, tool, nil, false); err != nil || res.Side != "organization" || w.remote.Called()[0].Token != "org" {
		t.Errorf("an allowed channel run: %+v %v", res, err)
	}
}

// revokeQueued has the work role revoke what the api queued for it: the
// remote servers' tokens, which only it opens.
func (w *world) revokeQueued() {
	w.t.Helper()
	for _, c := range w.queue.revokes {
		_ = w.runtime.Revoke(w.t.Context(), c) // best effort, as the job is
	}
	w.queue.revokes = nil
}
