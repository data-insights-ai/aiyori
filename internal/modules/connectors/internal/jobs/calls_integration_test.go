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
	"github.com/riverqueue/river"

	"github.com/data-insights-ai/aiyori/internal/app/migrations"
	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/internal/jobs"
)

// asking is a call whose yes comes while the job that asked is at work.
type asking struct {
	queue *jobs.Queue
	made  chan int
	at    int
}

func (a *asking) RunCall(ctx context.Context, id uuid.UUID) error {
	a.at++
	if a.at == 1 {
		for _, yes := range []string{"", "digest"} {
			if err := a.queue.EnqueueCall(ctx, id, yes); err != nil {
				return err
			}
		}
	}
	a.made <- a.at
	return nil
}

func (*asking) FailCall(context.Context, uuid.UUID) error { return nil }

// River takes a call's job once while it waits or runs, and the one of its
// yes although the job that asked still runs. It checks a job's options
// only on insertion, which no test without a database sees.
func TestAYesHasAJobOfItsOwn(t *testing.T) {
	db, _ := testdb.New(t)
	call := &asking{queue: &jobs.Queue{}, made: make(chan int, 4)}
	registry := periodic.New(periodic.Options{Schema: migrations.JobsSchema, MaxAttempts: river.MaxAttemptsDefault})
	registry.Queue(jobs.CallQueueName, 1)
	periodic.AddWorker(registry, jobs.NewCallWorker(call))
	client, err := registry.QueueClient(db.Pool(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	call.queue.Use(client)
	id := uuid.NewV7()
	for range 2 {
		if err := call.queue.EnqueueCall(t.Context(), id, ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := client.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(time.Minute)
	for want := 1; want <= 2; want++ {
		select {
		case <-call.made:
		case <-deadline:
			t.Fatalf("job %d never came", want)
		}
	}
	if err := client.Stop(t.Context()); err != nil {
		t.Error(err)
	}
	var n int
	err = db.Pool().QueryRow(t.Context(), `SELECT count(*) FROM jobs.river_job WHERE args ->> 'callId' = $1`, id.String()).Scan(&n)
	if err != nil || n != 2 {
		t.Errorf("%d jobs, %v; want the one that asked and the one of its yes", n, err)
	}
}
