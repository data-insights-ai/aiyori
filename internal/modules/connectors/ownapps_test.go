// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors_test

import (
	"errors"
	"maps"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// A person brings their own Google app for an account the installation's
// app does not serve: its secret is sealed and never answered, the
// sign-in, the refresh and the account's tools use its client, and its
// tokens open only for it.
func TestAPersonConnectsWithTheirOwnApp(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	g, srv := w.withGoogle()
	in := connectors.NewOwnApp{ServerID: srv.ID, ClientID: " own-123.apps.googleusercontent.com ", ClientSecret: "GOCSPX-secret"}
	key := identity.WithPrincipal(t.Context(), identity.Principal{UserID: w.adaID, Role: identity.RoleMember, KeyID: uuid.NewV7()})
	if _, err := w.service.AddOwnApp(key, in); !errors.Is(err, connectors.ErrForbidden) {
		t.Fatalf("an API key adds an app: %v", err)
	}
	_, err := w.service.AddOwnApp(w.ada, connectors.NewOwnApp{ServerID: srv.ID, ClientID: "own-1", ClientSecret: "a b"})
	if !errors.Is(err, connectors.ErrInvalidInput) {
		t.Errorf("a secret with a space: %v", err)
	}
	app, err := w.service.AddOwnApp(w.ada, in)
	if err != nil || app.ClientID != "own-123.apps.googleusercontent.com" || app.Sealed != nil {
		t.Fatalf("%+v %v", app, err)
	}
	if _, err := w.service.AddOwnApp(w.ada, in); !errors.Is(err, connectors.ErrConflict) {
		t.Errorf("the same client twice: %v", err)
	}
	if e := w.audit.Last(t); e.Action != audit.ConnectorAppAdded || strings.Contains(strings.Join(slices.Collect(maps.Values(e.Details)), " "), "GOCSPX") {
		t.Errorf("audit %+v", e)
	}
	w.app = app.ID
	c := w.connectGoogle(w.ada, g, srv, "ada@gmail.example", "calendar")
	if c.App != connectors.AppOwn || c.ClientID != app.ClientID {
		t.Fatalf("connected %+v", c)
	}
	if got := w.remote.Exchanged[len(w.remote.Exchanged)-1]; got.Get("client_id") != app.ClientID || got.Get("client_secret") != "GOCSPX-secret" {
		t.Errorf("the code went with %v", got)
	}
	// Another person cannot sign in with Ada's app.
	bob, _ := session(identity.RoleMember)
	_, err = w.service.StartSignIn(bob, connectors.SignInStart{ServerID: srv.ID, Side: connectors.SidePerson, AppID: app.ID})
	if !errors.Is(err, connectors.ErrInvalidInput) {
		t.Errorf("another person's app: %v", err)
	}
	w.now = w.now.Add(2 * time.Hour)
	if _, err := w.service.AccessToken(t.Context(), c.ID); err != nil {
		t.Fatal(err)
	}
	if f := w.remote.Refreshes[len(w.remote.Refreshes)-1]; f.Get("client_id") != app.ClientID || f.Get("client_secret") != "GOCSPX-secret" {
		t.Errorf("refreshed with %v", f)
	}
}

// An app's secret is replaced, never shown; it lists the accounts
// connected with it and goes, by its owner alone, once none is.
func TestAnOwnAppGoesOnceNoAccountUsesIt(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	g, srv := w.withGoogle()
	app, err := w.service.AddOwnApp(w.ada, connectors.NewOwnApp{ServerID: srv.ID, ClientID: "own-1", ClientSecret: "s"})
	if err != nil {
		t.Fatal(err)
	}
	w.app = app.ID
	c := w.connectGoogle(w.ada, g, srv, "ada@gmail.example", "calendar")
	bob, _ := session(identity.RoleMember)
	if _, err := w.service.ReplaceOwnAppSecret(w.ada, app.ID, "GOCSPX-new"); err != nil {
		t.Fatal(err)
	}
	listed, err := w.service.OwnApps(w.ada)
	if err != nil || len(listed) != 1 || !slices.Equal(listed[0].Accounts, []string{"ada@gmail.example"}) || listed[0].Sealed != nil {
		t.Errorf("listed %+v %v", listed, err)
	}
	if err := w.service.RemoveOwnApp(w.ada, app.ID); !errors.Is(err, connectors.ErrConflict) {
		t.Errorf("an app in use goes: %v", err)
	}
	if err := w.service.Disconnect(w.ada, c.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.service.RemoveOwnApp(bob, app.ID); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("another person removes it: %v", err)
	}
	if err := w.service.RemoveOwnApp(w.ada, app.ID); err != nil {
		t.Fatal(err)
	}
}

// With the admin's switch off, nobody adds or signs in with an own app,
// and the accounts connected with one stay but are not used, nor
// renewed nor removed; on again, they are.
func TestTheAdminDecidesWhetherPeopleUseTheirOwnApps(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	g, srv := w.withGoogle()
	app, err := w.service.AddOwnApp(w.ada, connectors.NewOwnApp{ServerID: srv.ID, ClientID: "own-1", ClientSecret: "s"})
	if err != nil {
		t.Fatal(err)
	}
	w.app = app.ID
	c := w.connectGoogle(w.ada, g, srv, "ada@gmail.example", "calendar")
	if _, err := w.service.UpdateServer(w.ada, srv.ID, connectors.ServerChange{OwnApps: new(false)}); !errors.Is(err, connectors.ErrForbidden) {
		t.Fatalf("a member turns it off: %v", err)
	}
	if _, err := w.service.UpdateServer(w.admin, srv.ID, connectors.ServerChange{OwnApps: new(false)}); err != nil {
		t.Fatal(err)
	}
	var problem *connectors.Failed
	_, err = w.service.AddOwnApp(w.ada, connectors.NewOwnApp{ServerID: srv.ID, ClientID: "own-2", ClientSecret: "s"})
	if !errors.As(err, &problem) || problem.Problem != connectors.ProblemOwnAppsOff {
		t.Errorf("an app added while off: %v", err)
	}
	if _, err := w.service.StartSignIn(w.ada, connectors.SignInStart{ServerID: srv.ID, Side: connectors.SidePerson, AppID: app.ID}); !errors.As(err, &problem) {
		t.Errorf("a sign-in while off: %v", err)
	}
	tools, err := w.service.BuiltinTools().Tools(t.Context(), module.AssistantToolContext{PersonID: w.adaID})
	if err != nil || len(tools.Tools) != 0 {
		t.Errorf("offered %+v %v", tools, err)
	}
	w.now = w.now.Add(61 * 24 * time.Hour)
	if err := w.service.RenewAccounts(t.Context(), "google"); err != nil || w.remote.Refreshed != 0 {
		t.Errorf("renewed while off: %d %v", w.remote.Refreshed, err)
	}
	if _, err := w.service.UpdateServer(w.admin, srv.ID, connectors.ServerChange{OwnApps: new(true)}); err != nil {
		t.Fatal(err)
	}
	if list, err := w.service.AccountsOf(t.Context(), "google", w.adaID); err != nil || len(list) != 1 || list[0].ID != c.ID {
		t.Errorf("accounts once on again %+v %v", list, err)
	}
}

// An app removed while a sign-in with it finishes: the connection is not
// kept, and the grant Google gave meanwhile is revoked, as nobody could
// refresh or revoke it with the app gone.
func TestASignInFailsWhenItsAppGoesMeanwhile(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	g, srv := w.withGoogle()
	app, err := w.service.AddOwnApp(w.ada, connectors.NewOwnApp{ServerID: srv.ID, ClientID: "own-1", ClientSecret: "s"})
	if err != nil {
		t.Fatal(err)
	}
	g.accounts["access-ada"] = "ada@gmail.example"
	w.remote.Tokens = connectors.Tokens{Access: "access-ada", Refresh: "refresh-ada", Expiry: w.now.Add(time.Hour)}
	w.remote.Scope = "openid email calendar"
	to, err := w.service.StartSignIn(w.ada, connectors.SignInStart{ServerID: srv.ID, Side: connectors.SidePerson, Accesses: []string{"calendar"}, AppID: app.ID})
	if err != nil {
		t.Fatal(err)
	}
	w.remote.BeforeExchange = func() {
		if err := w.service.RemoveOwnApp(w.ada, app.ID); err != nil {
			t.Error(err)
		}
	}
	u, _ := url.Parse(to)
	_, err = w.service.FinishSignIn(w.ada, connectors.SignInAnswer{State: u.Query().Get("state"), Code: "code", Iss: "https://accounts.example"})
	if !errors.Is(err, connectors.ErrAppGone) {
		t.Fatalf("finished with the app gone: %v", err)
	}
	if conns, _ := w.service.Connections(w.ada, connectors.ConnectionFilter{Side: connectors.SidePerson}); len(conns) != 0 {
		t.Errorf("kept %+v", conns)
	}
	if !slices.Contains(w.remote.Revoked, "refresh-ada") {
		t.Errorf("revoked %v", w.remote.Revoked)
	}
}
