// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package app

import (
	"context"
	"testing"
	"time"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// What the work role commits to the outbox wakes the api's relay at once,
// each on its own login, instead of at the relay's poll.
func TestTheWorkRolesCommitWakesTheAPIsRelay(t *testing.T) {
	_, name := testdb.New(t)
	woken := make(chan struct{}, 8)
	go func() {
		_ = listenForWork(loginPool(t, name, "aiyori_app"), func() { woken <- struct{}{} })(t.Context())
	}()
	awaitWake(t, woken) // Listen wakes once it listens
	work := loginPool(t, name, "aiyori_work")
	err := work.InTx(t.Context(), func(ctx context.Context) error {
		return notifyingOutbox(work).cores.Write(ctx, outbox.Live("test", "test", []byte(`{}`)))
	})
	if err != nil {
		t.Fatal(err)
	}
	awaitWake(t, woken)
}

// loginPool connects to the test database name as login.
func loginPool(t *testing.T, name, login string) *pgxbackend.Pool {
	t.Helper()
	dsn := testdb.Server() + " dbname=" + name + " user=" + login
	pg, err := pgxbackend.Connect(t.Context(), pgxbackend.Config{DSN: dsn, AllowPlaintextLoopbackForTests: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pg.Close() })
	return pg
}

// awaitWake fails the test unless the relay is woken; its deadline only
// catches a hang.
func awaitWake(t *testing.T, woken <-chan struct{}) {
	t.Helper()
	select {
	case <-woken:
	case <-time.After(time.Minute):
		t.Fatal("the relay was not woken")
	}
}
