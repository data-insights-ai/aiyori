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

// Written is what a store wrote for others to hear so far: how many
// events of its writes, and the connectors it told Removed, in any order.
type Written func() (events int, removed []uuid.UUID)

// StoreContract is what every connectors.Store holds: this package's fake
// in its unit test and the postgres store in its integration test, so the
// fake cannot drift from the real store. open returns a store whose
// catalog holds no server but the built-in ones, and what it wrote; each
// event the contract passes has one topic.
func StoreContract(t *testing.T, open func(t *testing.T) (connectors.Store, Written)) {
	t.Run("the catalog: unique names, listed by name, on by default", func(t *testing.T) { s, w := open(t); catalog(t, s, w) })
	t.Run("bindings: one per server and scope, listed by creation", func(t *testing.T) { s, w := open(t); bindings(t, s, w) })
	t.Run("a binding's import and its removal", func(t *testing.T) { s, w := open(t); imported(t, s, w) })
	t.Run("connections: one per side, owner and account, saved again in place", func(t *testing.T) { s, w := open(t); connections(t, s, w) })
	t.Run("a refresh stores the renewed tokens alone", func(t *testing.T) { s, w := open(t); refreshed(t, s, w) })
	t.Run("own apps: one per owner, server and client, kept while in use", func(t *testing.T) { s, w := open(t); apps(t, s, w) })
	t.Run("installation apps: one per server, gone with their connections", func(t *testing.T) { s, w := open(t); installationApps(t, s, w) })
	t.Run("built-in entries: as their module says, an admin's settings kept", func(t *testing.T) { s, _ := open(t); builtinEntries(t, s) })
	t.Run("a workflow's calls: made once, allowed, emptied and purged", func(t *testing.T) { s, _ := open(t); calls(t, s) })
	t.Run("a server goes with all of its own, a person with their own", func(t *testing.T) { s, w := open(t); cascades(t, s, w) })
}

// at is when the contract's rows were made, as PostgreSQL keeps times.
var at = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

// changed is an event with one topic, which the postgres store writes
// once.
var changed = connectors.Event{Type: connectors.ConnectorUpdated, ID: uuid.NewV7(), Scope: string(connectors.ScopeOrganization), Topics: []string{"contract"}}

func newServer(name string) connectors.Server {
	return connectors.Server{
		ID: uuid.NewV7(), Name: name, Title: "Title of " + name, Description: "A server.", URL: "https://" + name + ".example/mcp",
		Kind: connectors.KindMCP, Auth: connectors.AuthOAuth, ClientID: "client", Scopes: []string{"read", "write"},
		CreatedBy: uuid.NewV7(), CreatedAt: at,
	}
}

func addServer(t *testing.T, s connectors.Store, name string) connectors.Server {
	t.Helper()
	srv := newServer(name)
	if err := s.InsertServer(t.Context(), srv, changed); err != nil {
		t.Fatal(err)
	}
	return srv
}

func bind(t *testing.T, s connectors.Store, c connectors.Connector) connectors.Connector {
	t.Helper()
	if err := s.InsertConnector(t.Context(), c, changed); err != nil {
		t.Fatal(err)
	}
	return c
}

func newConnector(serverID uuid.UUID, scope connectors.Scope, owner uuid.UUID, created time.Time) connectors.Connector {
	return connectors.Connector{ID: uuid.NewV7(), ServerID: serverID, Scope: scope, OwnerID: owner, CreatedBy: uuid.NewV7(), CreatedAt: created}
}

func newConnection(serverID uuid.UUID, side connectors.Side, owner uuid.UUID, account string, connected time.Time) connectors.Connection {
	expires := connected.Add(time.Hour)
	return connectors.Connection{ //nolint:gosec // G101: endpoints of a test, no credential
		ID: uuid.NewV7(), ServerID: serverID, Side: side, OwnerID: owner, Account: account, App: connectors.AppOrganization,
		Issuer: "https://auth.example", TokenEndpoint: "https://auth.example/token", RevocationEndpoint: "https://auth.example/revoke",
		ClientID: "client", Resource: "https://server.example/mcp", Scopes: "read", Sealed: []byte("sealed"), ExpiresAt: &expires,
		ConnectedBy: uuid.NewV7(), ConnectedAt: connected,
	}
}

func save(t *testing.T, s connectors.Store, c connectors.Connection) uuid.UUID {
	t.Helper()
	id, err := s.SaveConnection(t.Context(), c, changed)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// wrote checks what the store wrote: events, and the removed connectors.
func wrote(t *testing.T, w Written, events int, removed ...uuid.UUID) {
	t.Helper()
	n, gone := w()
	slices.SortFunc(gone, uuid.UUID.Compare)
	slices.SortFunc(removed, uuid.UUID.Compare)
	if n != events || !slices.Equal(gone, removed) {
		t.Errorf("wrote %d events and removed %v, want %d and %v", n, gone, events, removed)
	}
}

func ids[V any](list []V, id func(V) uuid.UUID) []uuid.UUID {
	out := make([]uuid.UUID, len(list))
	for i, v := range list {
		out[i] = id(v)
	}
	return out
}

func connectorID(c connectors.Connector) uuid.UUID   { return c.ID }
func connectionID(c connectors.Connection) uuid.UUID { return c.ID }

func catalog(t *testing.T, s connectors.Store, w Written) {
	ctx := t.Context()
	zeta, alpha := addServer(t, s, "zeta-tools"), newServer("alpha-tools")
	alpha.Kind, alpha.Auth, alpha.ChannelsUseOrganization, alpha.Accesses = connectors.KindA2A, connectors.AuthToken, true, []string{"calendar"}
	if err := s.InsertServer(ctx, alpha, changed); err != nil {
		t.Fatal(err)
	}
	taken := newServer("zeta-tools")
	if err := s.InsertServer(ctx, taken, changed); !errors.Is(err, connectors.ErrConflict) {
		t.Errorf("a taken name: %v", err)
	}
	got, err := s.Server(ctx, alpha.ID)
	if err != nil || !sameServer(got, alpha) || !got.Enabled || !got.OwnApps {
		t.Errorf("as stored, on by default: %+v, %v", got, err)
	}
	if _, err := s.Server(ctx, uuid.NewV7()); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("an unknown server: %v", err)
	}
	all, err := s.Servers(ctx)
	ours := slices.DeleteFunc(all, func(srv connectors.Server) bool { return srv.ID != alpha.ID && srv.ID != zeta.ID })
	if err != nil || !slices.Equal(ids(ours, serverID), []uuid.UUID{alpha.ID, zeta.ID}) {
		t.Errorf("the catalog by name: %+v, %v", ours, err)
	}
	settings(t, s, alpha)
	wrote(t, w, 5)
}

func serverID(s connectors.Server) uuid.UUID { return s.ID }

// sameServer compares what an admin entered; a list stored empty reads
// back empty or nil.
func sameServer(got, want connectors.Server) bool {
	return got.ID == want.ID && got.Name == want.Name && got.Title == want.Title && got.Description == want.Description && got.URL == want.URL &&
		got.Kind == want.Kind && got.Auth == want.Auth && got.ClientID == want.ClientID && slices.Equal(got.Scopes, want.Scopes) &&
		got.ChannelsUseOrganization == want.ChannelsUseOrganization && slices.Equal(got.Accesses, want.Accesses) &&
		got.CreatedBy == want.CreatedBy && got.CreatedAt.Equal(want.CreatedAt)
}

// settings turns each of a server's settings off, which leaves the rest;
// an unknown server is not found and writes nothing.
func settings(t *testing.T, s connectors.Store, srv connectors.Server) {
	ctx := t.Context()
	for _, set := range []func(id uuid.UUID) error{
		func(id uuid.UUID) error { return s.SetChannelsUseOrganization(ctx, id, false, changed) },
		func(id uuid.UUID) error { return s.SetServerEnabled(ctx, id, false, changed) },
		func(id uuid.UUID) error { return s.SetServerOwnApps(ctx, id, false, changed) },
	} {
		if err := set(srv.ID); err != nil {
			t.Fatal(err)
		}
		if err := set(uuid.NewV7()); !errors.Is(err, connectors.ErrNotFound) {
			t.Errorf("a setting of an unknown server: %v", err)
		}
	}
	got, err := s.Server(ctx, srv.ID)
	srv.ChannelsUseOrganization = false
	if err != nil || !sameServer(got, srv) || got.Enabled || got.OwnApps {
		t.Errorf("all off: %+v, %v", got, err)
	}
}

func bindings(t *testing.T, s connectors.Store, w Written) {
	ctx := t.Context()
	drive, mail := addServer(t, s, "drive"), addServer(t, s, "mail")
	ada, bob, general, helper := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	org := bind(t, s, newConnector(drive.ID, connectors.ScopeOrganization, uuid.UUID{}, at.Add(3*time.Minute)))
	adas := bind(t, s, newConnector(drive.ID, connectors.ScopePerson, ada, at.Add(2*time.Minute)))
	adasMail := bind(t, s, newConnector(mail.ID, connectors.ScopePerson, ada, at))
	bobs := bind(t, s, newConnector(drive.ID, connectors.ScopePerson, bob, at.Add(time.Minute)))
	channel := bind(t, s, newConnector(mail.ID, connectors.ScopeChannel, general, at))
	assistant := bind(t, s, newConnector(mail.ID, connectors.ScopeAssistant, helper, at))
	for _, again := range []connectors.Connector{
		newConnector(drive.ID, connectors.ScopeOrganization, uuid.UUID{}, at), newConnector(drive.ID, connectors.ScopePerson, ada, at),
	} {
		if err := s.InsertConnector(ctx, again, changed); !errors.Is(err, connectors.ErrConflict) {
			t.Errorf("bound to %s twice: %v", again.Scope, err)
		}
	}
	if err := s.InsertConnector(ctx, newConnector(uuid.NewV7(), connectors.ScopeOrganization, uuid.UUID{}, at), changed); err == nil {
		t.Error("a binding of a server not in the catalog was stored")
	}
	got, err := s.Connector(ctx, adas.ID)
	if err != nil || got.ServerID != adas.ServerID || got.Scope != adas.Scope || got.OwnerID != adas.OwnerID ||
		got.CreatedBy != adas.CreatedBy || !got.CreatedAt.Equal(adas.CreatedAt) || got.Import != (connectors.Import{}) {
		t.Errorf("as stored: %+v, %v", got, err)
	}
	if _, err := s.Connector(ctx, uuid.NewV7()); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("an unknown connector: %v", err)
	}
	listed(t, s, []uuid.UUID{adasMail.ID, bobs.ID, adas.ID}, connectors.ScopePerson, nil)
	listed(t, s, []uuid.UUID{adasMail.ID, adas.ID}, connectors.ScopePerson, []uuid.UUID{ada})
	listed(t, s, nil, connectors.ScopePerson, []uuid.UUID{})
	listed(t, s, []uuid.UUID{org.ID}, connectors.ScopeOrganization, nil)
	ran(t, s, connectors.Run{ChannelID: general}, channel.ID, org.ID)
	ran(t, s, connectors.Run{PersonID: ada, AssistantID: helper}, adasMail.ID, assistant.ID, adas.ID, org.ID)
	ran(t, s, connectors.Run{}, org.ID)
	wrote(t, w, 8)
}

func listed(t *testing.T, s connectors.Store, want []uuid.UUID, scope connectors.Scope, owners []uuid.UUID) {
	t.Helper()
	got, err := s.Connectors(t.Context(), scope, owners)
	if err != nil || !slices.Equal(ids(got, connectorID), want) {
		t.Errorf("the %s connectors of %v, by creation: %v, %v; want %v", scope, owners, ids(got, connectorID), err, want)
	}
}

func ran(t *testing.T, s connectors.Store, run connectors.Run, want ...uuid.UUID) {
	t.Helper()
	got, err := s.RunConnectors(t.Context(), run)
	if err != nil || !slices.Equal(ids(got, connectorID), want) {
		t.Errorf("the connectors of a run %+v, by creation: %v, %v; want %v", run, ids(got, connectorID), err, want)
	}
}

func imported(t *testing.T, s connectors.Store, w Written) {
	ctx := t.Context()
	srv := addServer(t, s, "drive")
	c := newConnector(srv.ID, connectors.ScopeChannel, uuid.NewV7(), at)
	c.Import = connectors.Import{State: connectors.ImportDone, Count: 9}
	bind(t, s, c)
	if got, err := s.Connector(ctx, c.ID); err != nil || got.Import != (connectors.Import{}) {
		t.Errorf("a new binding has imported nothing: %+v, %v", got.Import, err)
	}
	done := at.Add(time.Hour)
	i := connectors.Import{State: connectors.ImportFailed, Count: 2, Problem: connectors.ProblemTooLarge, At: &done}
	if err := s.SetImport(ctx, c.ID, i, changed); err != nil {
		t.Fatal(err)
	}
	got, err := s.Connector(ctx, c.ID)
	if err != nil || got.Import.State != i.State || got.Import.Count != i.Count || got.Import.Problem != i.Problem ||
		got.Import.At == nil || !got.Import.At.Equal(done) {
		t.Errorf("the import: %+v, %v", got.Import, err)
	}
	if err := s.SetImport(ctx, uuid.NewV7(), i, changed); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("an import of an unknown connector: %v", err)
	}
	if err := s.DeleteConnector(ctx, c.ID, changed); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteConnector(ctx, c.ID, changed); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("a connector deleted twice: %v", err)
	}
	if _, err := s.Connector(ctx, c.ID); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("a deleted connector: %v", err)
	}
	// An import that found its connector gone tells it again.
	if err := s.TellRemoved(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	wrote(t, w, 4, c.ID, c.ID)
}
