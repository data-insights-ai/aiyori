// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors_test

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// An admin sets up the installation's Google client; its secret is sealed and never answered, nor audited, and the
// sign-in and the refresh use the client set now. Nobody else reads or
// changes it, and a remote server has none.
func TestAnAdminSetsUpTheInstallationsApp(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	g, srv := w.withGoogle()
	in := connectors.NewInstallationApp{ClientID: " org-1.apps.googleusercontent.com ", ClientSecret: "GOCSPX-org"}
	if _, err := w.service.SetInstallationApp(w.ada, srv.ID, in); !errors.Is(err, connectors.ErrForbidden) {
		t.Errorf("a member sets it: %v", err)
	}
	if _, err := w.service.InstallationApp(w.ada, srv.ID); !errors.Is(err, connectors.ErrForbidden) {
		t.Errorf("a member reads it: %v", err)
	}
	if err := w.service.RemoveInstallationApp(w.ada, srv.ID); !errors.Is(err, connectors.ErrForbidden) {
		t.Errorf("a member removes it: %v", err)
	}
	if _, err := w.service.SetInstallationApp(w.admin, w.server.ID, in); !errors.Is(err, connectors.ErrInvalidInput) {
		t.Errorf("a remote server's: %v", err)
	}
	before := len(w.store.Events())
	set, err := w.service.SetInstallationApp(w.admin, srv.ID, in)
	if err != nil || set.ClientID != "org-1.apps.googleusercontent.com" || set.Sealed != nil {
		t.Fatalf("%+v %v", set, err)
	}
	e := w.audit.Last(t)
	if e.Action != audit.ConnectorInstallationAppSet || strings.Contains(strings.Join(slices.Collect(maps.Values(e.Details)), " "), "GOCSPX") {
		t.Errorf("audit %+v", e)
	}
	events := w.store.Events()[before:]
	if len(events) != 1 || events[0].Type != connectors.ServerUpdated || events[0].Module == nil {
		t.Fatalf("events %+v", events)
	}
	change, err := connectors.AppChangeOf(events[0].Module.Payload)
	if err != nil || change.Name != "google" || change.Removed || events[0].Module.Name != connectors.InstallationAppChanged {
		t.Errorf("module event %+v %v", change, err)
	}
	got, err := w.service.InstallationApp(w.admin, srv.ID)
	if err != nil || got.ClientID != set.ClientID || got.Sealed != nil {
		t.Errorf("read %+v %v", got, err)
	}
	c := w.connectGoogle(w.ada, g, srv, "ada@example.org", "calendar")
	if c.App != connectors.AppOrganization || c.ClientID != set.ClientID {
		t.Fatalf("connected %+v", c)
	}
	w.now = w.now.Add(2 * time.Hour)
	if _, err := w.service.AccessToken(t.Context(), c.ID); err != nil {
		t.Fatal(err)
	}
	if f := w.remote.Refreshes[len(w.remote.Refreshes)-1]; f.Get("client_id") != set.ClientID || f.Get("client_secret") != "GOCSPX-org" {
		t.Errorf("refreshed with %v", f)
	}
}

// Removing the installation's app ends the connections signed in with
// it, revoked; those of people's own apps stay. Without it nobody signs
// in with it, and the modules that build on Google hear it went.
func TestRemovingTheInstallationsAppEndsItsConnections(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	g, srv := w.withGoogle()
	installed := w.connectGoogle(w.ada, g, srv, "ada@example.org", "calendar")
	app, err := w.service.AddOwnApp(w.ada, connectors.NewOwnApp{ServerID: srv.ID, ClientID: "own-1", ClientSecret: "s"})
	if err != nil {
		t.Fatal(err)
	}
	w.app = app.ID
	own := w.connectGoogle(w.ada, g, srv, "ada@gmail.example", "calendar")
	if has, err := w.service.HasInstallationApp(t.Context(), "google"); err != nil || !has {
		t.Fatalf("set up: %v %v", has, err)
	}
	if err := w.service.RemoveInstallationApp(w.admin, srv.ID); err != nil {
		t.Fatal(err)
	}
	if e := w.audit.Last(t); e.Action != audit.ConnectorInstallationAppRemoved {
		t.Errorf("audit %+v", e)
	}
	events := w.store.Events()
	change, err := connectors.AppChangeOf(events[len(events)-1].Module.Payload)
	if err != nil || !change.Removed || change.Name != "google" {
		t.Errorf("module event %+v %v", change, err)
	}
	list, err := w.service.AccountsOf(t.Context(), "google", w.adaID)
	if err != nil || len(list) != 1 || list[0].ID != own.ID {
		t.Errorf("left %+v %v", list, err)
	}
	if !slices.Contains(w.remote.Revoked, "refresh-ada@example.org") || slices.Contains(w.remote.Revoked, "refresh-ada@gmail.example") {
		t.Errorf("revoked %v", w.remote.Revoked)
	}
	if _, err := w.service.AccessToken(t.Context(), installed.ID); !errors.Is(err, connectors.ErrNotConnected) {
		t.Errorf("the installation's connection: %v", err)
	}
	if has, err := w.service.HasInstallationApp(t.Context(), "google"); err != nil || has {
		t.Errorf("removed: %v %v", has, err)
	}
	if _, err := w.service.InstallationApp(w.admin, srv.ID); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("read after removal: %v", err)
	}
	_, err = w.service.StartSignIn(w.ada, connectors.SignInStart{ServerID: srv.ID, Side: connectors.SidePerson, Accesses: []string{"calendar"}})
	if problem(err) != connectors.ProblemNoClient {
		t.Errorf("signed in without the app: %v", err)
	}
	if err := w.service.RemoveInstallationApp(w.admin, srv.ID); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("removed twice: %v", err)
	}
}

// A new client ends the connections signed in with the one it replaces,
// revoked; setting the same client again keeps them.
func TestANewClientEndsTheConnectionsOfTheOldOne(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	g, srv := w.withGoogle()
	c := w.connectGoogle(w.ada, g, srv, "ada@example.org", "calendar")
	if _, err := w.service.SetInstallationApp(w.admin, srv.ID, connectors.NewInstallationApp{ClientID: "client", ClientSecret: "cs2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.service.AccessToken(t.Context(), c.ID); err != nil {
		t.Errorf("the same client again: %v", err)
	}
	if _, err := w.service.SetInstallationApp(w.admin, srv.ID, connectors.NewInstallationApp{ClientID: "org-2", ClientSecret: "cs"}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.service.AccessToken(t.Context(), c.ID); !errors.Is(err, connectors.ErrNotConnected) {
		t.Errorf("a connection of the old client: %v", err)
	}
	if !slices.Contains(w.remote.Revoked, "refresh-ada@example.org") {
		t.Errorf("revoked %v", w.remote.Revoked)
	}
}
