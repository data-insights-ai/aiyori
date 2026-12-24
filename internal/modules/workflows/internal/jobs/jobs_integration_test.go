// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package jobs_test

import (
	"context"
	"log/slog"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/data-insights-ai/aiyori/internal/app/migrations"
	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/jobs"
)

// moving is a run of three steps: each job enqueues the next while it is
// at work, as the store does when a run moves.
type moving struct {
	pool  *pgxpool.Pool
	queue *jobs.Queue
	steps chan int
	at    int
}

func (m *moving) Advance(ctx context.Context, id uuid.UUID) error {
	m.at++
	if m.at < 3 {
		err := pgx.BeginFunc(ctx, m.pool, func(tx pgx.Tx) error { return m.queue.EnqueueTx(ctx, tx, id) })
		if err != nil {
			return err
		}
	}
	m.steps <- m.at
	return nil
}

func (m *moving) Retire(context.Context, uuid.UUID, uuid.UUID) error { return nil }

// queueOf is the queue of the workers of runs, as the api builds it.
func queueOf(t *testing.T, pool *pgxpool.Pool, runs jobs.Runs, queue *jobs.Queue) *river.Client[pgx.Tx] {
	t.Helper()
	registry := periodic.New(periodic.Options{Schema: migrations.JobsSchema, MaxAttempts: river.MaxAttemptsDefault})
	registry.Queue(jobs.QueueName, 1)
	jobs.AddWorker(registry, runs)
	client, err := registry.QueueClient(pool, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	queue.Use(client)
	return client
}

// River takes a run's job and the one it enqueues for the run's next step
// while it is at work. It checks a job's options only on insertion, which
// no test without a database sees.
func TestARunMovesFromJobToJob(t *testing.T) {
	db, _ := testdb.New(t)
	pool, queue := db.Pool(), &jobs.Queue{}
	run := &moving{pool: pool, queue: queue, steps: make(chan int, 3)}
	client := queueOf(t, pool, run, queue)
	err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error { return queue.EnqueueTx(t.Context(), tx, uuid.NewV7()) })
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(time.Minute)
	for want := 1; want <= 3; want++ {
		select {
		case got := <-run.steps:
			if got != want {
				t.Fatalf("step %d, want %d", got, want)
			}
		case <-deadline:
			t.Fatalf("step %d never came", want)
		}
	}
	if err := client.Stop(t.Context()); err != nil {
		t.Error(err)
	}
}

// Sweeps while no worker runs add one job for an idle run, beside the
// run's own.
func TestSweepsGiveAnIdleRunOneJob(t *testing.T) {
	db, _ := testdb.New(t)
	pool, queue := db.Pool(), &jobs.Queue{}
	queueOf(t, pool, &moving{}, queue)
	run := uuid.NewV7()
	for _, insert := range []func(context.Context, pgx.Tx, uuid.UUID) error{queue.EnqueueTx, queue.RequeueTx, queue.RequeueTx} {
		err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error { return insert(t.Context(), tx, run) })
		if err != nil {
			t.Fatal(err)
		}
	}
	var n int
	err := pool.QueryRow(t.Context(), `SELECT count(*) FROM jobs.river_job WHERE args ->> 'runId' = $1`, run.String()).Scan(&n)
	if err != nil || n != 2 {
		t.Errorf("%d jobs, %v, want the run's and one of the sweeps", n, err)
	}
}

// A retirement enqueued after another of the same account ran is worked
// too: the first may have found the account still the workflow's.
func TestARetirementRunsAgainAfterOneThatIsDone(t *testing.T) {
	db, _ := testdb.New(t)
	pool, queue := db.Pool(), &jobs.Queue{}
	queueOf(t, pool, &moving{}, queue)
	account, workflow := uuid.NewV7(), uuid.NewV7()
	for range 2 {
		err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error { return queue.RetireTx(t.Context(), tx, account, workflow) })
		if err != nil {
			t.Fatal(err)
		}
		_, err = pool.Exec(t.Context(), `UPDATE jobs.river_job SET state = 'completed', finalized_at = now() WHERE kind = $1`, jobs.RetireKind)
		if err != nil {
			t.Fatal(err)
		}
	}
	var n int
	err := pool.QueryRow(t.Context(), `SELECT count(*) FROM jobs.river_job WHERE kind = $1`, jobs.RetireKind).Scan(&n)
	if err != nil || n != 2 {
		t.Errorf("%d retirements, %v, want both", n, err)
	}
}
