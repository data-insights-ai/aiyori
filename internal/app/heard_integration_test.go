// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package app

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/data-insights-ai/aiyori/internal/app/idempotency"
	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// heardClient is the api's client of the modules' queues for heard, as
// the api builds it (featureClient), not started.
func heardClient(t *testing.T, pool *pgxbackend.Pool, heard *hearings, built []module.Built) *river.Client[pgx.Tx] {
	t.Helper()
	client, err := featureClient(pool, heard.listen(built), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func heardJobs(t *testing.T, pool *pgxbackend.Pool) map[string]string {
	t.Helper()
	rows, err := pool.Pool().Query(t.Context(), `SELECT queue, state FROM jobs.river_job WHERE kind = 'module.heard'`)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for rows.Next() {
		var queue, state string
		if err := rows.Scan(&queue, &state); err != nil {
			t.Fatal(err)
		}
		if _, twice := out[queue]; twice {
			t.Errorf("two jobs on %s", queue)
		}
		out[queue] = state
	}
	return out
}

// A resent entry inserts no second job; the jobs are in the database
// before any worker runs, so an api that stops then loses nothing; once
// they run, the failing module's job has failed its attempt and waits to
// be tried again while the other module's is done. A first retry due
// within River's scheduler interval goes back to available rather than
// retryable, so the test reads the attempt and its error, not the state.
func TestTheModulesJobsAreDurableUniqueAndApart(t *testing.T) {
	pool, _ := testdb.New(t)
	heard := &hearings{}
	client := heardClient(t, pool, heard, listening(
		func(context.Context, []byte) error { return errors.New("down") },
		func(context.Context, []byte) error { return nil },
	))
	entry := disabledEntry(t, uuid.NewV7())
	for range 2 {
		if err := heard.hand(t.Context(), entry); err != nil {
			t.Fatal(err)
		}
	}
	if jobs := heardJobs(t, pool); len(jobs) != 2 || jobs["heard_first"] != "available" || jobs["heard_second"] != "available" {
		t.Fatalf("before any worker runs: %v", jobs)
	}
	events, stop := client.Subscribe(river.EventKindJobCompleted, river.EventKindJobFailed)
	defer stop()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if err := client.Start(ctx); err != nil {
		t.Fatal(err)
	}
	awaitJobs(t, events, map[string]river.EventKind{"heard_first": river.EventKindJobFailed, "heard_second": river.EventKindJobCompleted})
	if err := client.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	var state string
	var attempt, failures int
	err := pool.Pool().QueryRow(t.Context(), `SELECT state, attempt, coalesce(array_length(errors, 1), 0)
		FROM jobs.river_job WHERE queue = 'heard_first'`).Scan(&state, &attempt, &failures)
	if err != nil || state == "completed" || state == "discarded" || attempt < 1 || failures < 1 {
		t.Errorf("the failing module's job: %s after %d attempts, %d errors, %v", state, attempt, failures, err)
	}
	if jobs := heardJobs(t, pool); jobs["heard_second"] != "completed" {
		t.Errorf("the healthy module's job: %v", jobs)
	}
}

// The relay's client inserts the modules' jobs with River's own number of
// tries, though its registry gives its jobs three: a module's outage of a
// few seconds loses no event.
func TestTheRelaysJobsOutliveAnOutage(t *testing.T) {
	pool, _ := testdb.New(t)
	client, err := jobRegistry().InsertOnly(pool.Pool(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	hear := func(context.Context, []byte) error { return nil }
	heard := &hearings{client: client}
	heard.listen(listening(hear, hear))
	if err := heard.hand(t.Context(), disabledEntry(t, uuid.NewV7())); err != nil {
		t.Fatal(err)
	}
	if _, err := client.InsertMany(t.Context(), []river.InsertManyParams{idempotency.ExpiredJob(uuid.NewV7(), uuid.NewV7())}); err != nil {
		t.Fatal(err)
	}
	var jobs, fewest int
	err = pool.Pool().QueryRow(t.Context(), `SELECT count(*), min(max_attempts) FROM jobs.river_job`).Scan(&jobs, &fewest)
	if err != nil || jobs != 3 || fewest != river.MaxAttemptsDefault {
		t.Errorf("%d jobs of at least %d tries, %v; want 3 of %d", jobs, fewest, err, river.MaxAttemptsDefault)
	}
}

// awaitJobs waits until each queue's job reported its event, or fails
// after a deadline that only a hang reaches.
func awaitJobs(t *testing.T, events <-chan *river.Event, want map[string]river.EventKind) {
	t.Helper()
	deadline := time.After(time.Minute)
	for len(want) > 0 {
		select {
		case e := <-events:
			if want[e.Job.Queue] == e.Kind {
				delete(want, e.Job.Queue)
			}
		case <-deadline:
			t.Fatalf("no event yet for %v", want)
		}
	}
}
