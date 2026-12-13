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

func newApp(serverID, owner uuid.UUID, client string, created time.Time) connectors.OwnApp {
	return connectors.OwnApp{ID: uuid.NewV7(), ServerID: serverID, OwnerID: owner, ClientID: client, Sealed: []byte("secret"), CreatedAt: created}
}

func addApp(t *testing.T, s connectors.Store, a connectors.OwnApp) connectors.OwnApp {
	t.Helper()
	if err := s.InsertApp(t.Context(), a, changed); err != nil {
		t.Fatal(err)
	}
	a.UpdatedAt = a.CreatedAt
	return a
}

func appID(a connectors.OwnApp) uuid.UUID { return a.ID }

func sameApp(got, want connectors.OwnApp) bool {
	return got.ID == want.ID && got.ServerID == want.ServerID && got.OwnerID == want.OwnerID && got.ClientID == want.ClientID &&
		string(got.Sealed) == string(want.Sealed) && got.CreatedAt.Equal(want.CreatedAt) && got.UpdatedAt.Equal(want.UpdatedAt)
}

func apps(t *testing.T, s connectors.Store, w Written) {
	ctx := t.Context()
	srv := addServer(t, s, "google-own")
	ada := uuid.NewV7()
	late, early := addApp(t, s, newApp(srv.ID, ada, "late", at.Add(time.Minute))), addApp(t, s, newApp(srv.ID, ada, "early", at))
	addApp(t, s, newApp(srv.ID, uuid.NewV7(), "late", at))
	if err := s.InsertApp(ctx, newApp(srv.ID, ada, "late", at), changed); !errors.Is(err, connectors.ErrConflict) {
		t.Errorf("a client's app twice: %v", err)
	}
	if err := s.InsertApp(ctx, newApp(uuid.NewV7(), ada, "else", at), changed); err == nil {
		t.Error("an app of a server not in the catalog was stored")
	}
	if got, err := s.App(ctx, late.ID); err != nil || !sameApp(got, late) {
		t.Errorf("as stored, updated when made: %+v, %v", got, err)
	}
	if got, err := s.AppOf(ctx, ada, srv.ID, "early"); err != nil || !sameApp(got, early) {
		t.Errorf("ada's of a client: %+v, %v", got, err)
	}
	if _, err := s.AppOf(ctx, uuid.NewV7(), srv.ID, "early"); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("another person's of a client: %v", err)
	}
	if list, err := s.Apps(ctx, ada); err != nil || !slices.Equal(ids(list, appID), []uuid.UUID{early.ID, late.ID}) {
		t.Errorf("ada's, by creation: %v, %v", ids(list, appID), err)
	}
	updated := at.Add(time.Hour)
	if err := s.SetAppSecret(ctx, late.ID, []byte("new secret"), updated, changed); err != nil {
		t.Fatal(err)
	}
	late.Sealed, late.UpdatedAt = []byte("new secret"), updated
	if got, err := s.App(ctx, late.ID); err != nil || !sameApp(got, late) {
		t.Errorf("a new secret: %+v, %v", got, err)
	}
	if err := s.SetAppSecret(ctx, uuid.NewV7(), nil, updated, changed); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("a secret of an unknown app: %v", err)
	}
	inUse(t, s, late)
	wrote(t, w, 1+3+1+3)
}

// inUse: an app goes only once no connection of its owner signed in with
// it; an unknown one is not found.
func inUse(t *testing.T, s connectors.Store, a connectors.OwnApp) {
	t.Helper()
	ctx := t.Context()
	c := newConnection(a.ServerID, connectors.SidePerson, a.OwnerID, "ada@example.org", at)
	c.App, c.ClientID = connectors.AppOwn, a.ClientID
	save(t, s, c)
	if err := s.DeleteApp(ctx, a.ID, changed); !errors.Is(err, connectors.ErrConflict) {
		t.Errorf("an app in use: %v", err)
	}
	if err := s.DeleteConnection(ctx, c.ID, changed); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteApp(ctx, a.ID, changed); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteApp(ctx, a.ID, changed); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("an app deleted twice: %v", err)
	}
}

func cascades(t *testing.T, s connectors.Store, w Written) {
	ctx := t.Context()
	gone, stays := addServer(t, s, "gone"), addServer(t, s, "stays")
	ada, general := uuid.NewV7(), uuid.NewV7()
	goneOrg := bind(t, s, newConnector(gone.ID, connectors.ScopeOrganization, uuid.UUID{}, at))
	goneChannel := bind(t, s, newConnector(gone.ID, connectors.ScopeChannel, general, at))
	adas := bind(t, s, newConnector(stays.ID, connectors.ScopePerson, ada, at))
	channel := bind(t, s, newConnector(stays.ID, connectors.ScopeChannel, ada, at)) // a channel's, though its id is ada's
	goneConn, goneApp := save(t, s, newConnection(gone.ID, connectors.SideOrganization, uuid.UUID{}, "", at)), addApp(t, s, newApp(gone.ID, ada, "c", at))
	if err := s.DeleteServer(ctx, gone.ID, changed); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteServer(ctx, gone.ID, changed); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("a server deleted twice: %v", err)
	}
	if _, err := s.Connection(ctx, goneConn); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("a connection to a deleted server: %v", err)
	}
	if _, err := s.App(ctx, goneApp.ID); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("an app of a deleted server: %v", err)
	}
	listed(t, s, []uuid.UUID{adas.ID}, connectors.ScopePerson, nil)
	erased(t, s, stays.ID, ada, general)
	listed(t, s, nil, connectors.ScopePerson, nil)
	listed(t, s, []uuid.UUID{channel.ID}, connectors.ScopeChannel, nil)
	wrote(t, w, 2+4+2+1+3, goneOrg.ID, goneChannel.ID, adas.ID)
}

// erased erases ada: her own connections and apps go, the channel's
// stay.
func erased(t *testing.T, s connectors.Store, serverID, ada, channel uuid.UUID) {
	t.Helper()
	ctx := t.Context()
	adas := save(t, s, newConnection(serverID, connectors.SidePerson, ada, "", at))
	channels := save(t, s, newConnection(serverID, connectors.SideChannel, channel, "", at))
	app := addApp(t, s, newApp(serverID, ada, "c", at))
	if err := s.ErasePerson(ctx, ada); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Connection(ctx, adas); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("an erased person's connection: %v", err)
	}
	if _, err := s.App(ctx, app.ID); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("an erased person's app: %v", err)
	}
	if _, err := s.Connection(ctx, channels); err != nil {
		t.Errorf("a channel's connection after a person's erasure: %v", err)
	}
}
