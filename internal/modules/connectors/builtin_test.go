// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors_test

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/auth/oauth2/v2"
	"github.com/bds421/rho-kit/core/v2/secret"
	xoauth2 "golang.org/x/oauth2"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// google is a built-in connector in memory: its app, the accesses of a
// scope (each access its own scope), the account of an access token, and
// a calendar and a Drive tool that answer with the input they got.
type google struct {
	accounts map[string]string
	calls    []string
	// entry is its catalog entry; title and accesses change with a release.
	entry connectors.BuiltinEntry
	// writes are the tools that write, beside those that read.
	writes []connectors.BuiltinTool
	// thread is whom a reply reaches (Recipients), unknown when nil; err
	// fails every call.
	thread []string
	err    error
	// lookingUp and calling, when set, run in the next lookup of the
	// recipients and the next call.
	lookingUp, calling func()
}

func newGoogle() *google {
	return &google{accounts: map[string]string{}, entry: connectors.BuiltinEntry{
		ID: uuid.NewV7(), Name: "google", Title: "Google", Description: "Your Google.",
		Accesses: []string{
			"calendar", "calendarDetails", "calendarWrite", "drive", "driveWrite", "documents",
			"personalMail", "personalMailDrafts", "personalMailSend", "personalMailModify",
		},
	}}
}

func (g *google) Entry() connectors.BuiltinEntry { return g.entry }

func (g *google) App(_ context.Context, redirect string, accesses []string, account string, client connectors.BuiltinClient) (connectors.BuiltinApp, error) {
	p := oauth2.Provider{
		Issuer: "https://accounts.example", IssParameter: true,
		AuthURL: "https://accounts.example/auth", TokenURL: "https://accounts.example/token",
		ClientID: client.ID, ClientSecret: secret.NewFromString(client.Secret),
		AuthStyle: xoauth2.AuthStyleInParams, RedirectURL: redirect, Scopes: append([]string{"openid", "email"}, accesses...), AuthParams: url.Values{},
	}
	if account != "" {
		p.AuthParams.Set("login_hint", account)
	}
	return connectors.BuiltinApp{Provider: p, Revocation: "https://accounts.example/revoke"}, nil
}

func (g *google) Granted(scopes string) []string {
	return slices.DeleteFunc(strings.Fields(scopes), func(s string) bool { return s == "openid" || s == "email" })
}

func (g *google) Account(t *xoauth2.Token, clientID string) (connectors.BuiltinAccount, error) {
	if a, ok := g.accounts[t.AccessToken]; ok && (clientID == "client" || strings.HasPrefix(clientID, "own-") || strings.HasPrefix(clientID, "org-")) {
		return connectors.BuiltinAccount{Address: a, Subject: "sub-" + a}, nil
	}
	return connectors.BuiltinAccount{}, errors.New("no ID token")
}

func (g *google) Tools() []connectors.BuiltinTool {
	schema := map[string]any{"type": "object", "properties": map[string]any{"account": map[string]any{"type": "string"}}}
	return append([]connectors.BuiltinTool{
		{Name: "calendar_free_busy", Group: module.ToolGroupCalendar, Schema: schema, Access: "calendar"},
		{Name: "drive_search", Group: module.ToolGroupDrive, Schema: schema, Access: "drive"},
	}, g.writes...)
}

func (g *google) Groups() []module.ToolGroup {
	return []module.ToolGroup{{Name: module.ToolGroupCalendar, Does: "Reading the calendar"}}
}

func (g *google) Call(_ context.Context, at module.AssistantToolContext, name string, input jsontext.Value) (module.ToolResult, error) {
	once(&g.calling)
	g.calls = append(g.calls, at.PersonID.String()+" "+name+" "+string(input))
	return module.ToolResult{Text: string(input)}, g.err
}

// once runs a hook that is set, and only once.
func once(hook *func()) {
	if fn := *hook; fn != nil {
		*hook = nil
		fn()
	}
}

func (g *google) Recipients(context.Context, module.AssistantToolContext, string, jsontext.Value) ([]string, error) {
	once(&g.lookingUp)
	if g.thread == nil {
		return nil, errors.New("no such thread")
	}
	return g.thread, nil
}

// withGoogle is the world with the built-in connector google, its
// catalog entry as the api's start writes it, and the installation's app.
func (w *world) withGoogle() (*google, connectors.Server) {
	w.t.Helper()
	g, srv := w.withGoogleUnset()
	if _, err := w.service.SetInstallationApp(w.admin, srv.ID, connectors.NewInstallationApp{ClientID: "client", ClientSecret: "cs"}); err != nil {
		w.t.Fatal(err)
	}
	return g, srv
}

// withGoogleUnset is Google in the catalog, without an installation app.
func (w *world) withGoogleUnset() (*google, connectors.Server) {
	w.t.Helper()
	g := newGoogle()
	w.provide(g)
	srv, err := w.store.Server(w.t.Context(), g.entry.ID)
	if err != nil {
		w.t.Fatal(err)
	}
	return g, srv
}

// removeInstallationApp removes Google's installation app, as an admin.
func (w *world) removeInstallationApp(srv connectors.Server) {
	w.t.Helper()
	if err := w.service.RemoveInstallationApp(w.admin, srv.ID); err != nil {
		w.t.Fatal(err)
	}
}

// connectGoogle signs ctx's caller in at Google with account, asking for
// accesses, which Google grants; with w.app, through that own app.
func (w *world) connectGoogle(ctx context.Context, g *google, srv connectors.Server, account string, accesses ...string) connectors.Connected {
	w.t.Helper()
	token := "access-" + account
	g.accounts[token] = account
	w.remote.Tokens = connectors.Tokens{Access: token, Refresh: "refresh-" + account, Expiry: w.now.Add(time.Hour)}
	w.remote.Scope = strings.Join(append([]string{"openid", "email"}, accesses...), " ")
	to, err := w.service.StartSignIn(ctx, connectors.SignInStart{
		ServerID: srv.ID, Side: connectors.SidePerson, Accesses: accesses, AppID: w.app, ReturnTo: "/settings/connectors",
	})
	if err != nil {
		w.t.Fatal(err)
	}
	u, _ := url.Parse(to)
	if !strings.HasPrefix(to, "https://accounts.example/auth") || u.Query().Get("redirect_uri") != "https://chat.example/connectors/callback" {
		w.t.Errorf("the sign-in goes to %s", to)
	}
	c, err := w.service.FinishSignIn(ctx, connectors.SignInAnswer{State: u.Query().Get("state"), Code: "code", Iss: "https://accounts.example"})
	if err != nil {
		w.t.Fatal(err)
	}
	return c
}

// A person connects one Google account and then another, each with what
// they asked for and Google granted; the sign-in goes back to the page it
// came from. Only a person's own side, accesses of the catalog, an
// account of theirs and a page of the web app are taken.
func TestAPersonConnectsTwoGoogleAccounts(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	g, srv := w.withGoogle()
	first := w.connectGoogle(w.ada, g, srv, "ada@example.org", "calendar", "drive")
	if first.Account != "ada@example.org" || !slices.Equal(first.Accesses, []string{"calendar", "drive"}) ||
		first.ReturnTo != "/settings/connectors" || first.Sealed != nil {
		t.Fatalf("first %+v", first)
	}
	second := w.connectGoogle(w.ada, g, srv, "ada@example.net", "personalMail")
	if second.Account != "ada@example.net" || second.ID == first.ID {
		t.Fatalf("second %+v", second)
	}
	own, err := w.service.Connections(w.ada, connectors.ConnectionFilter{Side: connectors.SidePerson})
	if err != nil || len(own) != 2 || !slices.Equal(own[0].Granted, []string{"calendar", "drive"}) {
		t.Fatalf("connections %+v %v", own, err)
	}
	for name, in := range map[string]connectors.SignInStart{
		"an access not offered": {ServerID: srv.ID, Side: connectors.SidePerson, Accesses: []string{"payroll"}},
		"another's account":     {ServerID: srv.ID, Side: connectors.SidePerson, Account: "bob@example.org"},
		"another origin":        {ServerID: srv.ID, Side: connectors.SidePerson, ReturnTo: "//evil.example/x"},
	} {
		if _, err := w.service.StartSignIn(w.ada, in); !errors.Is(err, connectors.ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, err = w.service.StartSignIn(w.admin, connectors.SignInStart{ServerID: srv.ID, Side: connectors.SideOrganization})
	if !errors.Is(err, connectors.ErrInvalidInput) {
		t.Errorf("the organization's side: %v", err)
	}
	to, err := w.service.StartSignIn(w.ada, connectors.SignInStart{
		ServerID: srv.ID, Side: connectors.SidePerson, Account: " Ada@Example.NET ", Accesses: []string{"drive"},
	})
	if u, _ := url.Parse(to); err != nil || u.Query().Get("login_hint") != "ada@example.net" {
		t.Errorf("adding to an account of hers: %s %v", to, err)
	}
	_, err = w.service.Create(w.admin, connectors.NewConnector{ServerID: srv.ID, Scope: connectors.ScopePerson, OwnerID: w.adaID})
	if !errors.Is(err, connectors.ErrInvalidInput) {
		t.Errorf("a built-in connector was bound: %v", err)
	}
}

// A run is offered the tools one of the asker's accounts grants, which
// name the accounts they may read, and learns what is not connected; an
// admin turns Google off (never removes it), and then nobody's run has
// it. A call reaches the provider for the run's person.
func TestARunHasTheToolsTheAskersAccountsGrant(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	g, srv := w.withGoogle()
	tools := w.service.BuiltinTools()
	at := module.AssistantToolContext{PersonID: w.adaID}
	if o, err := tools.Tools(w.ada, at); err != nil || len(o.Tools) != 0 || len(o.Missing) != 2 || o.Missing[0].Reason != module.MissingNotConnected {
		t.Fatalf("before connecting: %+v %v", o, err)
	}
	w.connectGoogle(w.ada, g, srv, "ada@example.org", "calendar")
	w.connectGoogle(w.ada, g, srv, "ada@example.net", "calendar")
	o, err := tools.Tools(w.ada, at)
	if err != nil || len(o.Tools) != 1 || o.Tools[0].Name != "calendar_free_busy" || len(o.Missing) != 1 || o.Missing[0].Group != module.ToolGroupDrive {
		t.Fatalf("offer %+v %v", o, err)
	}
	account := o.Tools[0].Schema["properties"].(map[string]any)["account"].(map[string]any)
	if !slices.Equal(account["enum"].([]string), []string{"ada@example.org", "ada@example.net"}) {
		t.Errorf("account input %+v", account)
	}
	if g.Tools()[0].Schema["properties"].(map[string]any)["account"].(map[string]any)["enum"] != nil {
		t.Error("the shared spec was changed")
	}
	res, err := tools.Call(w.ada, at, "calendar_free_busy", jsontext.Value(`{"account":"ada@example.net"}`))
	if err != nil || res.Text != `{"account":"ada@example.net"}` {
		t.Errorf("call %+v %v", res, err)
	}
	if _, err := tools.Call(w.ada, at, "send_mail", jsontext.Value(`{}`)); !errors.Is(err, module.ErrUnknownTool) {
		t.Errorf("an unknown tool: %v", err)
	}
	if _, err := w.service.UpdateServer(w.ada, srv.ID, connectors.ServerChange{Enabled: new(false)}); err == nil {
		t.Error("a member turned Google off")
	}
	if _, err := w.service.UpdateServer(w.admin, srv.ID, connectors.ServerChange{Enabled: new(false)}); err != nil {
		t.Fatal(err)
	}
	if o, _ := tools.Tools(w.ada, at); len(o.Tools) != 0 || len(o.Missing) != 2 || o.Missing[0].Reason != module.MissingDisabled {
		t.Errorf("turned off: %+v", o)
	}
	if list, err := w.service.AccountsOf(t.Context(), "google", w.adaID); err != nil || len(list) != 0 {
		t.Errorf("accounts while off: %+v %v", list, err)
	}
	if err := w.service.DeleteServer(w.admin, srv.ID); err == nil {
		t.Error("a built-in connector was removed")
	}
	if _, err := w.service.UpdateServer(w.admin, w.server.ID, connectors.ServerChange{Enabled: new(false)}); !errors.Is(err, connectors.ErrInvalidInput) {
		t.Errorf("a remote server turned off: %v", err)
	}
	if _, err := w.service.UpdateServer(w.admin, srv.ID, connectors.ServerChange{Enabled: new(true)}); err != nil {
		t.Fatal(err)
	}
	w.removeInstallationApp(srv)
	if o, _ := tools.Tools(w.ada, at); len(o.Tools) != 0 || o.Missing[0].Reason != module.MissingDisabled {
		t.Errorf("without an app: %+v", o)
	}
}

// What a connection may be used for is the person's: anyone who manages
// it takes an access away, only a browser session gives one back, and
// never one the grant lacks.
func TestAPersonChoosesWhatAnAccountIsUsedFor(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	g, srv := w.withGoogle()
	c := w.connectGoogle(w.ada, g, srv, "ada@example.org", "calendar", "calendarDetails")
	key := identity.WithPrincipal(t.Context(), identity.Principal{UserID: w.adaID, Role: identity.RoleMember, KeyID: uuid.NewV7()})
	changed, err := w.service.UpdateConnection(key, c.ID, []string{"calendar"})
	if err != nil || !slices.Equal(changed.Accesses, []string{"calendar"}) || !slices.Equal(changed.Granted, []string{"calendar", "calendarDetails"}) {
		t.Fatalf("off: %+v %v", changed, err)
	}
	if _, err := w.service.UpdateConnection(key, c.ID, []string{"calendar", "calendarDetails"}); !errors.Is(err, connectors.ErrForbidden) {
		t.Errorf("a key gave an access back: %v", err)
	}
	if _, err := w.service.UpdateConnection(w.ada, c.ID, []string{"drive"}); !errors.Is(err, connectors.ErrInvalidInput) {
		t.Errorf("an access the grant lacks: %v", err)
	}
	bob, _ := session(identity.RoleMember)
	if _, err := w.service.UpdateConnection(bob, c.ID, nil); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("another person's connection: %v", err)
	}
	if changed, err = w.service.UpdateConnection(w.ada, c.ID, []string{"calendarDetails", "calendar"}); err != nil || len(changed.Accesses) != 2 {
		t.Errorf("on again: %+v %v", changed, err)
	}
	// Connecting the account again for drive keeps what she chose.
	again := w.connectGoogle(w.ada, g, srv, "ada@example.org", "drive")
	if !slices.Equal(again.Accesses, []string{"drive"}) {
		t.Errorf("connected again %+v", again)
	}
	if entries := w.audit.Entries(); !slices.ContainsFunc(entries, func(e audit.Entry) bool {
		return e.Action == audit.ConnectorAccessesChanged && e.Details["domain"] == "example.org"
	}) {
		t.Errorf("audit %+v", entries)
	}
}

// The module that provides Google reads a person's accounts and a fresh
// token for one, without a caller; and grants old enough to lapse unused
// are renewed, one Google refused removed.
func TestTheProvidingModuleUsesAndRenewsTheConnections(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	g, srv := w.withGoogle()
	w.connectGoogle(w.ada, g, srv, "ada@example.org", "drive")
	list, err := w.service.AccountsOf(t.Context(), "google", w.adaID)
	if err != nil || len(list) != 1 || list[0].Account != "ada@example.org" || !slices.Equal(list[0].Accesses, []string{"drive"}) {
		t.Fatalf("accounts %+v %v", list, err)
	}
	if token, err := w.service.AccessToken(t.Context(), list[0].ID); err != nil || token == "" {
		t.Fatalf("token %q %v", token, err)
	}
	w.connectGoogle(w.ada, g, srv, "ada@example.net", "calendar")
	w.now = w.now.Add(61 * 24 * time.Hour)
	if err := w.service.RenewAccounts(t.Context(), "google"); err != nil || w.remote.Refreshed != 2 {
		t.Fatalf("renewed %d: %v", w.remote.Refreshed, err)
	}
	if err := w.service.RenewAccounts(t.Context(), "google"); err != nil || w.remote.Refreshed != 2 {
		t.Errorf("renewed again at once: %d, %v", w.remote.Refreshed, err)
	}
	w.now = w.now.Add(61 * 24 * time.Hour)
	w.remote.RefuseRefresh = http.StatusBadRequest
	if err := w.service.RenewAccounts(t.Context(), "google"); err != nil {
		t.Fatal(err)
	}
	if list, _ := w.service.AccountsOf(t.Context(), "google", w.adaID); len(list) != 0 {
		t.Errorf("refused grants stayed: %+v", list)
	}
	if _, err := w.service.AccessToken(t.Context(), uuid.NewV7()); !errors.Is(err, connectors.ErrNotConnected) {
		t.Errorf("a connection that went: %v", err)
	}
}

// A disabled person's connections go at once, revoked, told to them
// alone; twice is no error.
func TestADisabledPersonsConnectionsGo(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	g, srv := w.withGoogle()
	w.connectGoogle(w.ada, g, srv, "ada@example.org", "calendar")
	payload := []byte(`{"userId":"` + w.adaID.String() + `"}`)
	for range 2 {
		if err := w.service.AccountDisabled(t.Context(), payload); err != nil {
			t.Fatal(err)
		}
	}
	if list, _ := w.service.AccountsOf(t.Context(), "google", w.adaID); len(list) != 0 || !slices.Contains(w.remote.Revoked, "refresh-ada@example.org") {
		t.Errorf("left %+v, revoked %v", list, w.remote.Revoked)
	}
}

// Google keeps one grant per account and app: while another person's
// connection holds the same account, disconnecting one only deletes the
// row; the last one revokes the grant at Google.
func TestASharedGrantIsRevokedOnlyWithItsLastConnection(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	g, srv := w.withGoogle()
	bob, _ := session(identity.RoleMember)
	adas := w.connectGoogle(w.ada, g, srv, "team@example.org", "calendar")
	bobs := w.connectGoogle(bob, g, srv, "team@example.org", "drive")
	if adas.Subject != "sub-team@example.org" || bobs.Subject != adas.Subject || bobs.ID == adas.ID {
		t.Fatalf("connections %+v %+v", adas.Connection, bobs.Connection)
	}
	if err := w.service.Disconnect(w.ada, adas.ID); err != nil || len(w.remote.Revoked) != 0 {
		t.Fatalf("a shared grant was revoked: %v %v", w.remote.Revoked, err)
	}
	if err := w.service.Disconnect(bob, bobs.ID); err != nil || !slices.Equal(w.remote.Revoked, []string{"refresh-team@example.org"}) {
		t.Errorf("the last connection revoked %v: %v", w.remote.Revoked, err)
	}
}

// A Google answer whose ID token names no account connects nothing, and
// the log says which check refused it, never the address or a token.
func TestAnAnswerWithoutAccountIsLoggedByItsCheck(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, srv := w.withGoogle()
	w.remote.Tokens = connectors.Tokens{Access: "access-unknown", Refresh: "refresh-unknown", Expiry: w.now.Add(time.Hour)}
	to, err := w.service.StartSignIn(w.ada, connectors.SignInStart{ServerID: srv.ID, Side: connectors.SidePerson, Accesses: []string{"calendar"}})
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(to)
	_, err = w.service.FinishSignIn(w.ada, connectors.SignInAnswer{State: u.Query().Get("state"), Code: "code", Iss: "https://accounts.example"})
	if problem(err) != connectors.ProblemSignIn {
		t.Fatalf("finished: %v", err)
	}
	got := w.log.String()
	want := `check=account server=` + srv.ID.String() + ` builtin=true ownApp=false error="no ID token"`
	if !strings.Contains(got, want) || strings.Contains(got, "access-unknown") {
		t.Errorf("logged %s", got)
	}
}

// A run reads each group in the words of the built-in connector that
// provides it, at its catalog entry, connected or not.
func TestAGroupComesInItsProvidersWords(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	g, srv := w.withGoogle()
	at := module.AssistantToolContext{PersonID: w.adaID}
	before, err := w.service.BuiltinTools().Tools(w.ada, at)
	if err != nil {
		t.Fatal(err)
	}
	w.connectGoogle(w.ada, g, srv, "ada@example.org", "calendar")
	after, err := w.service.BuiltinTools().Tools(w.ada, at)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range []module.ToolOffer{before, after} {
		if len(o.Groups) != 1 || o.Groups[0].Connector != srv.ID || o.Groups[0].Does != "Reading the calendar" {
			t.Errorf("the groups' words %+v, provided at %s", o.Groups, srv.ID)
		}
	}
}

// A built-in connector's catalog entry is what its module says: a release
// that changes its title and accesses changes the entry under the same
// id, the admin's settings kept; a name a remote server has keeps the
// entry out, logged.
func TestABuiltinEntryIsWhatItsModuleSays(t *testing.T) {
	w := newWorld(t)
	g, srv := w.withGoogleUnset()
	if srv.Title != "Google" || !slices.Equal(srv.Accesses, g.entry.Accesses) || !srv.Enabled {
		t.Fatalf("the entry: %+v", srv)
	}
	if err := w.store.SetServerEnabled(t.Context(), srv.ID, false, connectors.Event{}); err != nil {
		t.Fatal(err)
	}
	g.entry.Title, g.entry.Accesses = "Google Workspace", append(g.entry.Accesses, "tasks")
	w.service.PutEntries(t.Context())
	got, err := w.store.Server(t.Context(), srv.ID)
	if err != nil || got.Title != "Google Workspace" || !slices.Contains(got.Accesses, "tasks") || got.Enabled {
		t.Errorf("the changed entry: %+v, %v", got, err)
	}
	other := newGoogle()
	other.entry.Name = "drive"
	w.provide(other)
	if _, err := w.store.Server(t.Context(), other.entry.ID); !errors.Is(err, connectors.ErrNotFound) ||
		!strings.Contains(w.log.String(), "catalog entry") {
		t.Errorf("a taken name: %v, %s", err, w.log.String())
	}
}
