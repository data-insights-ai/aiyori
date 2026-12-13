// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package testdb

import (
	"context"
	"sync"
	"testing"
	"time"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/app/cores"
	"github.com/data-insights-ai/aiyori/internal/chat"
	chatpostgres "github.com/data-insights-ai/aiyori/internal/chat/postgres"
	identitypostgres "github.com/data-insights-ai/aiyori/internal/identity/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// The core's stores on a test database, for a module's integration test
// that runs the core's real store (a post's id taken once, an answer
// enqueued in its message's transaction): a module may not import a core
// adapter, so the test asks here (docs/adr/0018-feature-modules.md).

// ChatStore is chat's store on pool, writing into the database's outbox,
// opening answers on answers when given, as the roles build it; it
// implements the ports of chat's parts too.
func ChatStore(pool *pgxbackend.Pool, answers ...chatpostgres.AnswerQueue) cores.ChatStore {
	store := chatpostgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	for _, a := range answers {
		store.SetAnswerQueue(a)
	}
	return store
}

// IdentityStore is identity's store on pool as the api builds it, writing
// its events into the database's outbox; accountsOnly builds it as the
// work role does, reading accounts alone.
func IdentityStore(pool *pgxbackend.Pool, accountsOnly bool) cores.IdentityStore {
	if accountsOnly {
		return identitypostgres.NewStore(pool, identitypostgres.WithAccountsOnly())
	}
	return identitypostgres.NewStore(pool, identitypostgres.WithOutbox(outbox.NewWriter(outbox.Table(pool), nil)))
}

// LockWaitLimit is how long AwaitLockWait waits for the sessions: long
// enough that only a lock that never queues reaches it, however busy the
// machine, and short enough that such a test fails instead of hanging.
var LockWaitLimit = time.Minute

// AwaitLockWait returns once n sessions on the test database wait on a
// lock (a second post of one id on the first's uncommitted row, two
// removals behind a held account), and fails the test after LockWaitLimit.
func AwaitLockWait(t *testing.T, pool *pgxbackend.Pool, n int) {
	t.Helper()
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	limit := time.After(LockWaitLimit)
	for {
		var waiting int
		err := pool.Pool().QueryRow(t.Context(),
			"SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'").Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting >= n {
			return
		}
		select {
		case <-limit:
			t.Fatalf("fewer than %d sessions waited on a lock", n)
		case <-tick.C:
		}
	}
}

// Stalled is chat's store on the test database for a post that stalls
// after it inserted its message, the transaction still open, until
// Release or the post's deadline; Inserted closes once it inserted.
type Stalled struct {
	chat.Store
	Inserted chan struct{}
	release  chan struct{}
	once     *sync.Once
}

// NewStalled is a Stalled on pool.
func NewStalled(pool *pgxbackend.Pool) Stalled {
	return Stalled{ChatStore(pool), make(chan struct{}), make(chan struct{}), &sync.Once{}}
}

// Release lets the stalled post commit; calling it again does nothing.
func (s Stalled) Release() { s.once.Do(func() { close(s.release) }) }

// InTx implements chat.Store, stalling in the transaction too.
func (s Stalled) InTx(ctx context.Context, fn func(context.Context, chat.Store) error) error {
	return s.Store.InTx(ctx, func(ctx context.Context, tx chat.Store) error {
		inner := s
		inner.Store = tx
		return fn(ctx, inner)
	})
}

// InsertMessage implements chat.Store: it inserts, tells Inserted and
// waits for Release.
func (s Stalled) InsertMessage(ctx context.Context, m chat.Message) error {
	if err := s.Store.InsertMessage(ctx, m); err != nil {
		return err
	}
	close(s.Inserted)
	select {
	case <-s.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
