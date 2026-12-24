// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package app

import (
	"cmp"
	"context"
	"log/slog"
	"os"
	"slices"
	"testing"
	"time"

	kitpostgres "github.com/bds421/rho-kit/app/postgres/v2"
	kitredis "github.com/bds421/rho-kit/app/redis/v2"
	kitapp "github.com/bds421/rho-kit/app/v2"
	redisconn "github.com/bds421/rho-kit/infra/redis/v2"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/runtime/v2/lifecycle"
	goredis "github.com/redis/go-redis/v9"

	"github.com/data-insights-ai/aiyori/internal/app/cores"
	"github.com/data-insights-ai/aiyori/internal/app/keyring/keyringtest"
	"github.com/data-insights-ai/aiyori/internal/app/testdb"
)

// The kit stops the whole service when a background task fails, and keeps
// it running when one finishes cleanly. Only the audit log's rotation
// marker, written once at start, and the write of each built-in
// connector's catalog entry (connectors' Provide) may finish; every other
// task serve's router registers runs until the shutdown, or the service
// would run on without it.
func TestEveryBackgroundTaskOfServeRunsUntilTheShutdown(t *testing.T) {
	pool, tasks := serveRole(t)
	if _, ok := tasks["audit-chain-key"]; !ok {
		t.Fatalf("serve registered %v", tasks)
	}
	runUntilShutdown(t, tasks, exists(pool, "SELECT 1 FROM audit.audit_log_events WHERE action = 'auditlog.chain_key_rotated'"), "audit-chain-key",
		"connector-entries")
}

// The same holds for the work role, whose River client creates its queue
// once it runs, without the storage key: its purge only deletes files.
func TestEveryBackgroundTaskOfWorkRunsUntilTheShutdown(t *testing.T) {
	pool, tasks := workRole(t)
	if tasks["job-queue"] == nil {
		t.Fatalf("work started no job client, registered %v", tasks)
	}
	runUntilShutdown(t, tasks, exists(pool, "SELECT 1 FROM jobs.river_queue WHERE name = 'assistant'"))
}

// workRole is the work role on the test services: its database and its
// background tasks, not started.
func workRole(t *testing.T) (*pgxbackend.Pool, map[string]func(context.Context) error) {
	t.Helper()
	pool, infra, tasks := roleInfrastructure(t, "aiyori_work")
	t.Setenv("STORAGE_ENCRYPTION_KEY", "")
	// The api's environment holds only the AI keys' public key; work opens them.
	private, _ := keyringtest.X25519PEM(t)
	t.Setenv("AI_KEYS_PRIVATE_KEY", private)
	cfg, err := loadWorkConfig()
	if err != nil {
		t.Fatal(err)
	}
	blobs, err := cfg.storage.BlobStore(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	newIdentity, _, err := cores.Identity(cfg.publicURL, origin(cfg.publicURL), 0)
	if err != nil {
		t.Fatal(err)
	}
	cfg.wire(slog.New(slog.DiscardHandler), blobs, newIdentity, nil)(infra)
	return pool, tasks
}

// An api killed at work leaves its jobs running in the database. The work
// role's leading client rescues them for another api: each is tried again,
// though no worker of the work role runs one; a kind it does not know is
// discarded.
func TestTheWorkRoleRescuesTheApisJobs(t *testing.T) {
	pool, tasks := workRole(t)
	kinds := []string{
		"module.heard", "idempotency.expired", "workflows.advance", "workflows.retire_account", "holds.export", "imports.step",
		"delivery.later", "delivery.confirm", "unknown",
	}
	if _, err := pool.Pool().Exec(t.Context(), `INSERT INTO jobs.river_job (kind, queue, state, args, attempt, max_attempts, attempted_at, attempted_by)
		SELECT kind, 'of_the_api', 'running', '{}', 1, 5, now() - interval '2 days', '{killed}' FROM unnest($1::text[]) kind`, kinds); err != nil {
		t.Fatal(err)
	}
	runUntilShutdown(t, tasks, exists(pool, `SELECT 1 FROM jobs.river_job WHERE queue = 'of_the_api' HAVING bool_and(state <> 'running')`))
	var discarded []string
	err := pool.Pool().QueryRow(t.Context(), `SELECT array_agg(kind) FROM jobs.river_job WHERE queue = 'of_the_api' AND state = 'discarded'`).
		Scan(&discarded)
	if err != nil || !slices.Equal(discarded, []string{"unknown"}) {
		t.Errorf("discarded %v, %v; want the unknown kind alone", discarded, err)
	}
}

// roleInfrastructure is the kit's infrastructure on the test services,
// the database as login, for a role to wire on: the database's pool, the infrastructure, and the
// background tasks the role registers there, by name.
func roleInfrastructure(t *testing.T, login string) (*pgxbackend.Pool, kitapp.Infrastructure, map[string]func(context.Context) error) {
	t.Helper()
	pool, name := testdb.New(t)
	setServeEnv(t, map[string]string{"STORAGE": "disk", "AI_PROVIDER": "fake"})
	pg := loginPool(t, name, login)
	redis, err := redisconn.Connect(&goredis.Options{Addr: cmp.Or(os.Getenv("TEST_REDIS"), "127.0.0.1:56470")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = redis.Close() })
	infra := withTestLimiters(t, kitapp.TestInfrastructure())
	infra.SetResource(kitpostgres.ResourceKey, pg)
	infra.SetResource(kitpostgres.NamedResourceKey(relayPoolName), testdb.Pool(t, name, login))
	infra.SetResource(kitredis.ResourceKey, redis)
	tasks := map[string]func(context.Context) error{}
	infra.Background = func(name string, fn func(context.Context) error) { tasks[name] = fn }
	infra.BackgroundWith = func(name string, fn func(context.Context) error, _ ...lifecycle.ComponentOption) { tasks[name] = fn }
	return pool, infra, tasks
}

// exists reports whether query finds a row.
func exists(pool *pgxbackend.Pool, query string) func(context.Context) bool {
	return func(ctx context.Context) bool {
		var found bool
		_ = pool.Pool().QueryRow(ctx, "SELECT EXISTS ("+query+")").Scan(&found)
		return found
	}
}

// runUntilShutdown runs a role's background tasks, waits until started
// says they did their work at start, and fails the test when a task ends
// before the shutdown: with an error, the kit stops the service; with
// nil, it keeps the service running without the task. Only the tasks
// named in mayFinish do their work once and finish cleanly.
func runUntilShutdown(t *testing.T, tasks map[string]func(context.Context) error, started func(context.Context) bool, mayFinish ...string) {
	t.Helper()
	ready := func(ctx context.Context, _ int) bool { return started(ctx) }
	if err := checkUntilShutdown(t.Context(), tasks, ready, time.Minute, mayFinish...); err != nil {
		t.Fatal(err)
	}
}
