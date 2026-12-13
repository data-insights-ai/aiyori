// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package jobs is the sandbox part's adapter on River: a sandbox run's job
// (SandboxQueue), which SandboxWorker hands to the script runner in the
// work role, on a queue of its own.
package jobs

import (
	"context"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/queue"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
)

// SandboxQueue enqueues the sandbox runs of skills' scripts and the browser on the shared River client.
type SandboxQueue struct{ *queue.Client }

// SandboxQueueName is the River queue of scripts' runs. Admission bounds
// what runs (assistant.Admit); a job exists only for a run it started.
const SandboxQueueName = "sandbox"

// SandboxSweepName is the periodic task that admits what fits, after a
// run that ended without admitting or a change of capacity.
const SandboxSweepName = "assistant.sandbox_sweep"

// SandboxKind is the River kind of a script's run.
const SandboxKind = "assistant.sandbox"

// sandboxArgs names the run only; its script, arguments and output stay
// in assistant.sandbox_runs.
type sandboxArgs struct {
	RunID uuid.UUID `json:"runId" river:"unique"`
}

// Kind implements river.JobArgs.
func (sandboxArgs) Kind() string { return SandboxKind }

// InsertOpts implements river.JobArgsWithInsertOpts. A second attempt
// does not run the script again (ScriptRunner.Run), so two suffice.
func (sandboxArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: SandboxQueueName, MaxAttempts: 2, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

// EnqueueSandboxTx inserts in tx the job of a run admission started; it
// implements the postgres store's SandboxQueue.
func (q *SandboxQueue) EnqueueSandboxTx(ctx context.Context, tx pgx.Tx, runID uuid.UUID) error {
	if err := q.InsertTx(ctx, tx, sandboxArgs{RunID: runID}, nil); err != nil {
		return fmt.Errorf("insert sandbox job: %w", err)
	}
	return nil
}

// Scripts is what the worker needs of assistant.ScriptRunner.
type Scripts interface {
	Run(ctx context.Context, id uuid.UUID, retry bool) error
}

// SandboxWorker works the runs of scripts.
type SandboxWorker struct {
	river.WorkerDefaults[sandboxArgs]
	scripts Scripts
}

// NewSandboxWorker returns the worker of scripts' runs.
func NewSandboxWorker(scripts Scripts) *SandboxWorker { return &SandboxWorker{scripts: scripts} }

// Work implements river.Worker: an attempt after the first does not run
// the script again.
func (w *SandboxWorker) Work(ctx context.Context, job *river.Job[sandboxArgs]) error {
	return w.scripts.Run(ctx, job.Args.RunID, job.Attempt > 1)
}

// Timeout implements river.Worker: the longest a script may run, its
// sandbox's setup and the writes around it.
func (w *SandboxWorker) Timeout(*river.Job[sandboxArgs]) time.Duration {
	return runs.MaxResources.Timeout + sandbox.SandboxSetup + time.Minute
}
