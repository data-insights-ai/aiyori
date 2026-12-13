// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectorstest

import (
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// installed is changed with a module event, which the store writes
// beside it.
var installed = connectors.Event{
	Type: connectors.ServerUpdated, ID: uuid.NewV7(), Scope: string(connectors.ScopeOrganization), Topics: []string{"contract"},
	Module: &connectors.ModuleEvent{
		Name: connectors.InstallationAppChanged, Payload: []byte(`{"type":"connector.installation_app_changed","name":"google-installed","removed":false}`),
	},
}

// addBuiltin adds a built-in connector to the catalog.
func addBuiltin(t *testing.T, s connectors.Store, name string) connectors.Server {
	t.Helper()
	srv := newServer(name)
	srv.Kind, srv.ClientID, srv.Scopes = connectors.KindBuiltin, "", nil
	if err := s.InsertServer(t.Context(), srv, changed); err != nil {
		t.Fatal(err)
	}
	return srv
}

// refusedWith: c signed in with client, which is not the installation's
// app, is not saved.
func refusedWith(t *testing.T, s connectors.Store, c connectors.Connection, client, why string) {
	t.Helper()
	c.ClientID = client
	if _, err := s.SaveConnection(t.Context(), c, changed); !errors.Is(err, connectors.ErrAppGone) {
		t.Errorf("saved with %s: %v", why, err)
	}
}

// replaceClient sets up srv's app with the client "first", which Ada
// connects with, sets it again, which keeps her connection, then
// replaces it with "second", which deletes it and answers it.
func replaceClient(t *testing.T, s connectors.Store, srv, ada uuid.UUID) {
	t.Helper()
	ctx := t.Context()
	a := connectors.InstallationApp{ServerID: srv, ClientID: "first", Sealed: []byte("s1"), UpdatedBy: uuid.NewV7(), UpdatedAt: at}
	for range 2 {
		if gone, err := s.PutInstallationApp(ctx, a, installed); err != nil || len(gone) != 0 {
			t.Fatalf("set %+v %v", gone, err)
		}
		if len(connectionsTo(t, s, srv)) == 0 {
			first := newConnection(srv, connectors.SidePerson, ada, "ada@first.example", at)
			first.ClientID = "first"
			save(t, s, first)
		}
	}
	a.ClientID, a.Sealed, a.UpdatedAt = "second", []byte("s2"), at.Add(time.Hour)
	gone, err := s.PutInstallationApp(ctx, a, installed)
	if err != nil || len(gone) != 1 || gone[0].ClientID != "first" || len(connectionsTo(t, s, srv)) != 0 {
		t.Fatalf("replaced, deleted %+v %v", gone, err)
	}
	got, err := s.InstallationApp(ctx, srv)
	if err != nil || got.ClientID != "second" || string(got.Sealed) != "s2" || got.UpdatedBy != a.UpdatedBy || !got.UpdatedAt.Equal(a.UpdatedAt) {
		t.Errorf("replaced %+v %v", got, err)
	}
}

// connectionsTo are the server's connections.
func connectionsTo(t *testing.T, s connectors.Store, srv uuid.UUID) []connectors.Connection {
	t.Helper()
	all, err := s.ServerConnections(t.Context(), srv)
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// installationApps: one per built-in server, replaced in place; a
// connection is saved only with its current client, and it goes with the
// connections signed in with it, never with those of people's own apps.
func installationApps(t *testing.T, s connectors.Store, w Written) {
	ctx := t.Context()
	srv := addBuiltin(t, s, "google-installed")
	wrote(t, w, 1)
	if _, err := s.InstallationApp(ctx, srv.ID); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("an app not set up: %v", err)
	}
	if _, err := s.DeleteInstallationApp(ctx, srv.ID, installed); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("removing an app not set up: %v", err)
	}
	ada := uuid.NewV7()
	early := newConnection(srv.ID, connectors.SidePerson, ada, "ada@example.org", at)
	early.ClientID = "second"
	refusedWith(t, s, early, "second", "no app")
	replaceClient(t, s, srv.ID, ada)
	wrote(t, w, 8)
	refusedWith(t, s, early, "first", "a client replaced")
	organization := save(t, s, early)
	own := newConnection(srv.ID, connectors.SidePerson, ada, "ada@gmail.example", at)
	own.App, own.ClientID = connectors.AppOwn, "own-1"
	addApp(t, s, newApp(srv.ID, ada, "own-1", at))
	ownID := save(t, s, own)
	gone, err := s.DeleteInstallationApp(ctx, srv.ID, installed)
	if err != nil || len(gone) != 1 || gone[0].ID != organization || string(gone[0].Sealed) != "sealed" {
		t.Fatalf("deleted %+v %v", gone, err)
	}
	if _, err := s.InstallationApp(ctx, srv.ID); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("after removal: %v", err)
	}
	if _, err := s.Connection(ctx, organization); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("a connection of the installation's app stayed: %v", err)
	}
	if _, err := s.Connection(ctx, ownID); err != nil {
		t.Errorf("a connection of an own app went: %v", err)
	}
}

// builtinEntries: a built-in connector's entry is written new as the
// columns default, then again under its id with what its module says now,
// keeping an admin's settings; a name another server has is refused.
func builtinEntries(t *testing.T, s connectors.Store) {
	t.Helper()
	ctx := t.Context()
	srv := newServer("builtin-entry")
	srv.URL, srv.Kind, srv.ClientID, srv.Scopes, srv.Accesses = "", connectors.KindBuiltin, "", nil, []string{"calendar"}
	if err := s.PutBuiltinServer(ctx, srv); err != nil {
		t.Fatal(err)
	}
	if err := s.SetServerEnabled(ctx, srv.ID, false, changed); err != nil {
		t.Fatal(err)
	}
	srv.Title, srv.Description, srv.Accesses = "Renamed", "Now with Drive.", []string{"calendar", "drive"}
	if err := s.PutBuiltinServer(ctx, srv); err != nil {
		t.Fatal(err)
	}
	got, err := s.Server(ctx, srv.ID)
	if err != nil || got.Title != "Renamed" || got.Description != "Now with Drive." || !slices.Equal(got.Accesses, srv.Accesses) ||
		got.Kind != connectors.KindBuiltin || got.Enabled || !got.OwnApps {
		t.Errorf("the entry again: %+v, %v", got, err)
	}
	other := addServer(t, s, "builtin-taken")
	clash := srv
	clash.ID, clash.Name = uuid.NewV7(), other.Name
	if err := s.PutBuiltinServer(ctx, clash); !errors.Is(err, connectors.ErrConflict) {
		t.Errorf("a taken name: %v", err)
	}
}
