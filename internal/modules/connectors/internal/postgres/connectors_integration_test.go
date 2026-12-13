// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

var connectorEvent = connectors.Event{
	Type: connectors.ConnectorUpdated, ID: uuid.NewV7(), Scope: "organization", Topics: []string{"user:" + uuid.NewV7().String()},
}

// The work role's login reads what runs use, refreshes a connection's
// tokens once per version under its row lock and records an import,
// without the outbox; the api's login stored them.
func TestTheWorkRoleRunsRefreshesAndImports(t *testing.T) {
	pool, name := testdb.New(t)
	ctx := t.Context()
	at := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	store := postgres.NewConnectors(pool, outbox.NewWriter(outbox.Table(pool), nil))
	srv := connectors.Server{
		Kind: connectors.KindMCP, ID: uuid.NewV7(), Name: "drive", Title: "Drive", URL: "https://drive.example/mcp",
		Auth: connectors.AuthOAuth, CreatedAt: at,
	}
	person := uuid.NewV7()
	own := connectors.Connector{ID: uuid.NewV7(), ServerID: srv.ID, Scope: connectors.ScopePerson, OwnerID: person, CreatedBy: person, CreatedAt: at}
	conn := connectors.Connection{
		ID: uuid.NewV7(), ServerID: srv.ID, Side: connectors.SidePerson, OwnerID: person, App: connectors.AppOrganization, Issuer: "https://auth.example",
		TokenEndpoint: "https://auth.example/token", ClientID: "client", Resource: srv.URL, Sealed: []byte("sealed-1"), ConnectedBy: person, ConnectedAt: at,
	}
	if err := store.InsertServer(ctx, srv, connectorEvent); err != nil {
		t.Fatal(err)
	}
	if err := store.InsertConnector(ctx, own, connectorEvent); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveConnection(ctx, conn, connectorEvent); err != nil {
		t.Fatal(err)
	}
	workPool := testdb.Pool(t, name, "aiyori_work")
	work := postgres.NewConnectors(workPool, nil)
	if bound, err := work.RunConnectors(ctx, connectors.Run{PersonID: person}); err != nil || len(bound) != 1 {
		t.Errorf("a personal run's connectors %+v, %v", bound, err)
	}
	stored, err := work.ConnectionOf(ctx, srv.ID, connectors.SidePerson, person, "")
	if err != nil {
		t.Fatal(err)
	}
	refreshUnderLock(t, workPool, work, stored)
	done := time.Now()
	if err := work.SetImport(ctx, own.ID, connectors.Import{State: connectors.ImportDone, Count: 1, At: &done}, connectorEvent); err != nil {
		t.Fatal(err)
	}
	if got, err := work.Connector(ctx, own.ID); err != nil || got.Import.State != connectors.ImportDone {
		t.Errorf("import %+v, %v", got.Import, err)
	}
}

// refreshUnderLock holds conn locked in one refresh while a second waits:
// the second reads what the first stored, never the tokens before it.
// The first is released only once the second waits for the row lock, as
// PostgreSQL reports it; no sleep.
func refreshUnderLock(t *testing.T, pool *pgxbackend.Pool, work *postgres.Connectors, conn connectors.Connection) {
	t.Helper()
	ctx := t.Context()
	inside, release := make(chan struct{}), make(chan struct{})
	first := make(chan error, 1)
	go func() {
		_, err := work.RefreshConnection(ctx, conn.ID, time.Now(), func(stored connectors.Connection) (*connectors.Connection, error) {
			close(inside)
			<-release
			stored.Sealed = []byte("sealed-2")
			return &stored, nil
		})
		first <- err
	}()
	<-inside
	second := make(chan connectors.Connection, 1)
	go func() {
		got, err := work.RefreshConnection(ctx, conn.ID, time.Now(), func(stored connectors.Connection) (*connectors.Connection, error) {
			second <- stored
			return nil, nil
		})
		if err != nil || got.Version != 2 {
			t.Errorf("the second refresh: %+v, %v", got, err)
		}
	}()
	testdb.AwaitLockWait(t, pool, 1)
	close(release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if seen := <-second; seen.Version != 2 || string(seen.Sealed) != "sealed-2" {
		t.Errorf("the second refresh saw version %d", seen.Version)
	}
}
