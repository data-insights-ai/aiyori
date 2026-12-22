// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package jobs is the feedback part's adapter on River: an evaluation's job
// (EvaluationQueue), which EvaluationWorker answers in the work role on a
// queue of its own.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/riverqueue/river"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/queue"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs/admission"
)

// EvaluationQueue enqueues evaluations on the shared River client.
type EvaluationQueue struct{ *queue.Client }

// EvaluationKind is the River kind of an evaluation's job: serve enqueues
// it once the evaluation is stored, the work role answers it.
const EvaluationKind = "assistant.evaluate"

// EvaluationQueueName is the River queue of evaluations, apart from the
// answers' so a long evaluation never holds a worker an answer waits for.
const EvaluationQueueName = "evaluations"

// EvaluationSweepName is the periodic task that fails the evaluation runs
// left writing (feedback.Evaluator.CloseStale).
const EvaluationSweepName = "assistant.evaluation_sweep"

// evaluationArgs names the evaluation only; its questions are in its row.
type evaluationArgs struct {
	EvaluationID uuid.UUID `json:"evaluationId" river:"unique"`
}

// Kind implements river.JobArgs.
func (evaluationArgs) Kind() string { return EvaluationKind }

// InsertOpts implements river.JobArgsWithInsertOpts: the evaluations'
// queue and the attempts of answers.
func (evaluationArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: EvaluationQueueName, MaxAttempts: queue.MaxAttempts, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

// EnqueueEvaluation implements feedback.Queue.
func (q *EvaluationQueue) EnqueueEvaluation(ctx context.Context, id uuid.UUID) error {
	if err := q.Insert(ctx, evaluationArgs{EvaluationID: id}, nil); err != nil {
		return fmt.Errorf("insert evaluation job: %w", err)
	}
	return nil
}

// Evaluations is what the worker needs of feedback.Evaluator.
type Evaluations interface {
	Evaluate(ctx context.Context, id uuid.UUID) error
	Abandon(ctx context.Context, id uuid.UUID) error
	Timeout() time.Duration
}

// EvaluationWorker works evaluation jobs: a failed attempt tries again
// with what is still missing, the last closes the evaluation as failed.
type EvaluationWorker struct {
	river.WorkerDefaults[evaluationArgs]
	evaluations Evaluations
}

// NewEvaluationWorker returns the worker of evaluation jobs.
func NewEvaluationWorker(evaluations Evaluations) *EvaluationWorker {
	return &EvaluationWorker{evaluations: evaluations}
}

// Work implements river.Worker.
func (w *EvaluationWorker) Work(ctx context.Context, job *river.Job[evaluationArgs]) error {
	err := w.evaluations.Evaluate(ctx, job.Args.EvaluationID)
	if admission.Interrupted(ctx, err) {
		// A stop of the work role, not an attempt that failed: the next
		// client answers what is missing.
		return river.JobSnooze(0)
	}
	if err != nil && job.Attempt >= job.MaxAttempts {
		return errors.Join(err, w.evaluations.Abandon(context.WithoutCancel(ctx), job.Args.EvaluationID))
	}
	return err
}

// Timeout implements river.Worker.
func (w *EvaluationWorker) Timeout(*river.Job[evaluationArgs]) time.Duration {
	return w.evaluations.Timeout()
}
