// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package idempotency

import (
	"context"
	"uuid"

	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/data-insights-ai/aiyori/internal/module"
)

// Queue is the queue of the checks after retention (Kept.Expired). The api
// works it, as its login alone reads the kept answers.
const Queue = "kept_answers"

// ExpiredArgs is the check of a channel's kept answers after a canonical
// messages.expired: it asks chat about each of their messages, so a job
// does it, and the relay that hears the event does not wait for it.
type ExpiredArgs struct {
	EventID uuid.UUID `json:"eventId" river:"unique"`
	Channel uuid.UUID `json:"channelId"`
}

// Kind implements river.JobArgs.
func (ExpiredArgs) Kind() string { return "idempotency.expired" }

// ExpiredJob is the check after the event event removed messages of
// channel; a resent event inserts nothing new. It is tried as often as the
// api's other jobs, though the relay's client inserts it.
func ExpiredJob(event, channel uuid.UUID) river.InsertManyParams {
	return river.InsertManyParams{
		Args:       ExpiredArgs{EventID: event, Channel: channel},
		InsertOpts: &river.InsertOpts{Queue: Queue, MaxAttempts: river.MaxAttemptsDefault, UniqueOpts: river.UniqueOpts{ByArgs: true}},
	}
}

// ExpiredJobs is the queue of the checks, each run by expired (Kept.Expired);
// use gets the client that works it.
func ExpiredJobs(expired func(ctx context.Context, channel uuid.UUID) error, use func(*river.Client[pgx.Tx])) module.Jobs {
	return module.Jobs{
		Queue: Queue, MaxWorkers: 1, Use: use,
		Register: func(r *periodic.Registry) { periodic.AddWorker(r, &ExpiredWorker{Expired: expired}) },
	}
}

// ExpiredWorker runs a check; its error has River try again later.
type ExpiredWorker struct {
	river.WorkerDefaults[ExpiredArgs]
	Expired func(ctx context.Context, channel uuid.UUID) error
}

// Work implements river.Worker.
func (w *ExpiredWorker) Work(ctx context.Context, job *river.Job[ExpiredArgs]) error {
	return w.Expired(ctx, job.Args.Channel)
}
