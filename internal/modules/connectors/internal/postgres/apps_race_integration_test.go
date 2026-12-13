// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// raceLimit bounds a call queued behind a held lock: only a lock that
// never frees reaches it, however busy the machine.
const raceLimit = time.Minute

// appRace is a built-in server and Ada with her own apps on it.
type appRace struct {
	pool  *pgxbackend.Pool
	store *postgres.Connectors
	app   func(client string) connectors.OwnApp
	conn  func(a connectors.OwnApp, account string) connectors.Connection
	ada   uuid.UUID
	at    time.Time
}

func newAppRace(t *testing.T) appRace {
	t.Helper()
	pool, _ := testdb.New(t)
	ctx := t.Context()
	store := postgres.NewConnectors(pool, outbox.NewWriter(outbox.Table(pool), nil))
	at := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	srv := connectors.Server{
		Kind: connectors.KindBuiltin, ID: uuid.NewV7(), Name: "own-google", Title: "Google", URL: "https://accounts.example",
		Auth: connectors.AuthOAuth, CreatedAt: at,
	}
	if err := store.InsertServer(ctx, srv, connectorEvent); err != nil {
		t.Fatal(err)
	}
	ada := uuid.NewV7()
	app := func(client string) connectors.OwnApp {
		a := connectors.OwnApp{ID: uuid.NewV7(), ServerID: srv.ID, OwnerID: ada, ClientID: client, Sealed: []byte("sealed"), CreatedAt: at}
		if err := store.InsertApp(ctx, a, connectorEvent); err != nil {
			t.Fatal(err)
		}
		return a
	}
	conn := func(a connectors.OwnApp, account string) connectors.Connection {
		return connectors.Connection{
			ID: uuid.NewV7(), ServerID: srv.ID, Side: connectors.SidePerson, OwnerID: ada, Account: account, App: connectors.AppOwn,
			Issuer: "https://accounts.example", ClientID: a.ClientID, Sealed: []byte("tokens"), ConnectedBy: ada, ConnectedAt: at,
		}
	}
	return appRace{pool: pool, store: store, app: app, conn: conn, ada: ada, at: at}
}

// A sign-in finishing while the app's removal holds its row waits, then
// finds the app gone. Without the lock it would not wait, and
// AwaitLockWait fails.
func TestASignInWaitsForItsAppsRemoval(t *testing.T) {
	r := newAppRace(t)
	pool, store, ctx := r.pool, r.store, t.Context()

	gone := r.app("own-1")
	removal := hold(t, pool)
	if _, err := removal.Exec(ctx, "SELECT id FROM connectors.apps WHERE id = $1 FOR UPDATE", gone.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := removal.Exec(ctx, "DELETE FROM connectors.apps WHERE id = $1", gone.ID); err != nil {
		t.Fatal(err)
	}
	saved := make(chan error, 1)
	go func() {
		_, err := store.SaveConnection(racing(t, ctx), r.conn(gone, "ada@gmail.example"), connectorEvent)
		saved <- err
	}()
	testdb.AwaitLockWait(t, pool, 1)
	if err := removal.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-saved; !errors.Is(err, connectors.ErrAppGone) {
		t.Errorf("saved with the app gone: %v", err)
	}
}

// An app's removal while a sign-in's save holds its row waits, then sees
// the connection and is refused.
func TestAnAppsRemovalWaitsForASignIn(t *testing.T) {
	r := newAppRace(t)
	pool, store, ctx, ada, at := r.pool, r.store, t.Context(), r.ada, r.at
	used := r.app("own-2")
	save := hold(t, pool)
	c := r.conn(used, "ada@gmail.example")
	q := gen.New(save)
	if _, err := q.LockAppOf(ctx, gen.LockAppOfParams{OwnerID: ada, ServerID: c.ServerID, ClientID: used.ClientID}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.UpsertConnection(ctx, gen.UpsertConnectionParams{
		ID: c.ID, ServerID: c.ServerID, Side: string(c.Side), OwnerID: &ada, Issuer: c.Issuer, ClientID: c.ClientID, Tokens: c.Sealed,
		ConnectedBy: ada, ConnectedAt: at, Account: c.Account, App: string(c.App), Accesses: []string{},
	}); err != nil {
		t.Fatal(err)
	}
	removed := make(chan error, 1)
	go func() { removed <- store.DeleteApp(racing(t, ctx), used.ID, connectorEvent) }()
	testdb.AwaitLockWait(t, pool, 1)
	if err := save.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-removed; !errors.Is(err, connectors.ErrConflict) {
		t.Errorf("removed an app in use: %v", err)
	}
}

// hold begins a transaction that the test's cleanup rolls back whatever
// happens, so the calls queued behind it always get their turn.
func hold(t *testing.T, pool *pgxbackend.Pool) pgx.Tx {
	t.Helper()
	tx, err := pool.Pool().Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	return tx
}

// racing is ctx with raceLimit, canceled at the test's end.
func racing(t *testing.T, ctx context.Context) context.Context {
	ctx, cancel := context.WithTimeout(ctx, raceLimit)
	t.Cleanup(cancel)
	return ctx
}

// installed sets up the server's installation app with client, and is
// a connection of Ada's signed in with it.
func (r appRace) installed(t *testing.T, client string) connectors.Connection {
	t.Helper()
	c := r.conn(connectors.OwnApp{ClientID: client}, "ada@example.org")
	c.App = connectors.AppOrganization
	a := connectors.InstallationApp{ServerID: c.ServerID, ClientID: client, Sealed: []byte("sealed"), UpdatedBy: r.ada, UpdatedAt: r.at}
	if _, err := r.store.PutInstallationApp(t.Context(), a, connectorEvent); err != nil {
		t.Fatal(err)
	}
	return c
}

// A sign-in with the installation's app finishing while the app's
// removal holds its row waits, then finds the app gone, and no
// connection is left with the removed client.
func TestASignInWaitsForTheInstallationAppsRemoval(t *testing.T) {
	r := newAppRace(t)
	pool, store, ctx := r.pool, r.store, t.Context()
	c := r.installed(t, "org-1")
	removal := hold(t, pool)
	if _, err := removal.Exec(ctx, "DELETE FROM connectors.installation_apps WHERE server_id = $1", c.ServerID); err != nil {
		t.Fatal(err)
	}
	saved := make(chan error, 1)
	go func() {
		_, err := store.SaveConnection(racing(t, ctx), c, connectorEvent)
		saved <- err
	}()
	testdb.AwaitLockWait(t, pool, 1)
	if err := removal.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-saved; !errors.Is(err, connectors.ErrAppGone) {
		t.Errorf("saved with the app gone: %v", err)
	}
	if _, err := store.Connection(ctx, c.ID); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("a connection with the removed client: %v", err)
	}
}

// The installation app's removal while a sign-in's save holds its row
// waits, then deletes that connection too and answers it, so its grant
// is revoked.
func TestTheInstallationAppsRemovalWaitsForASignIn(t *testing.T) {
	r := newAppRace(t)
	pool, store, ctx, ada := r.pool, r.store, t.Context(), r.ada
	c := r.installed(t, "org-2")
	save := hold(t, pool)
	q := gen.New(save)
	if _, err := q.LockInstallationAppOf(ctx, gen.LockInstallationAppOfParams{ServerID: c.ServerID, ClientID: c.ClientID}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.UpsertConnection(ctx, gen.UpsertConnectionParams{
		ID: c.ID, ServerID: c.ServerID, Side: string(c.Side), OwnerID: &ada, Issuer: c.Issuer, ClientID: c.ClientID, Tokens: c.Sealed,
		ConnectedBy: ada, ConnectedAt: r.at, Account: c.Account, App: string(c.App), Accesses: []string{},
	}); err != nil {
		t.Fatal(err)
	}
	type result struct {
		gone []connectors.Connection
		err  error
	}
	removed := make(chan result, 1)
	go func() {
		gone, err := store.DeleteInstallationApp(racing(t, ctx), c.ServerID, connectorEvent)
		removed <- result{gone, err}
	}()
	testdb.AwaitLockWait(t, pool, 1)
	if err := save.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	got := <-removed
	if got.err != nil || len(got.gone) != 1 || got.gone[0].ID != c.ID {
		t.Errorf("removed %+v %v", got.gone, got.err)
	}
	if _, err := store.Connection(ctx, c.ID); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("a connection with the removed client: %v", err)
	}
}

// A sign-in with the installation's client finishing while another
// client replaces it waits, then finds its client gone.
func TestASignInWaitsForItsClientsReplacement(t *testing.T) {
	r := newAppRace(t)
	pool, store, ctx := r.pool, r.store, t.Context()
	c := r.installed(t, "org-3")
	replacement := hold(t, pool)
	if _, err := replacement.Exec(ctx, "UPDATE connectors.installation_apps SET client_id = 'org-4' WHERE server_id = $1", c.ServerID); err != nil {
		t.Fatal(err)
	}
	saved := make(chan error, 1)
	go func() {
		_, err := store.SaveConnection(racing(t, ctx), c, connectorEvent)
		saved <- err
	}()
	testdb.AwaitLockWait(t, pool, 1)
	if err := replacement.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-saved; !errors.Is(err, connectors.ErrAppGone) {
		t.Errorf("saved with the client replaced: %v", err)
	}
}
