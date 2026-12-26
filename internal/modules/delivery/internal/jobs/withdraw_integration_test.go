// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package jobs_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"
	"github.com/riverqueue/river"

	"github.com/data-insights-ai/aiyori/internal/app/migrations"
	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/jobs"
)

// The readings of one span share a job, a later one has its own, and one
// whose transaction fails leaves none.
func TestTheReadingsOfASpanShareAWithdrawal(t *testing.T) {
	db, _ := testdb.New(t)
	registry := periodic.New(periodic.Options{Schema: migrations.JobsSchema, MaxAttempts: river.MaxAttemptsDefault})
	registry.Queue(jobs.QueueName, 1)
	jobs.AddWithdrawWorker(registry, func(context.Context, uuid.UUID) error { return nil })
	client, err := registry.QueueClient(db.Pool(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 27, 9, 0, 1, 0, time.UTC)
	queue := &jobs.Queue{Now: func() time.Time { return now }}
	queue.Use(client)
	person, failed := uuid.NewV7(), errors.New("failed")
	read := func(outcome error) {
		t.Helper()
		err := db.InTx(t.Context(), func(ctx context.Context) error {
			if err := queue.Withdraw(ctx, person); err != nil {
				return err
			}
			return outcome
		})
		if !errors.Is(err, outcome) {
			t.Fatal(err)
		}
	}
	queued := func(name string, want int) {
		t.Helper()
		var n int
		err := db.Pool().QueryRow(t.Context(), `SELECT count(*) FROM jobs.river_job WHERE kind = $1`, jobs.WithdrawKind).Scan(&n)
		if err != nil || n != want {
			t.Errorf("%s: %d jobs, %v; want %d", name, n, err, want)
		}
	}
	read(failed)
	queued("a failed transaction", 0)
	read(nil)
	now = now.Add(10 * time.Second)
	read(nil)
	queued("two readings of a span", 1)
	now = now.Add(10 * time.Second)
	read(nil)
	queued("one of the next", 2)
	if err := queue.Withdraw(t.Context(), person); err == nil {
		t.Error("a withdrawal outside a transaction was queued")
	}
}
