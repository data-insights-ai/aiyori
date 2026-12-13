// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package jobs is the workspace search's adapter on River: a person's question
// on its way from the api to the work role (QuestionQueue,
// QuestionWorker) and the index's periodic name.
package jobs

import (
	"context"
	"fmt"
	"time"
	"uuid"

	"github.com/riverqueue/river"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/queue"
)

// QuestionQueue enqueues the workspace search's questions on the shared River client.
type QuestionQueue struct{ *queue.Client }

// QuestionKind is the River kind of a workspace search's question: serve
// enqueues it once the question waits in Redis, the work role embeds it.
const QuestionKind = "assistant.search_question"

// SearchQueueName is the River queue of the questions, apart from the
// answers', so a search never waits behind an answer's long call.
const SearchQueueName = "search"

// IndexName is the periodic task that embeds the queued messages of the
// workspace search (workspace.Service.Index).
const IndexName = "assistant.embed"

// IndexEvery is how often the index embeds what is queued.
const IndexEvery = time.Minute

// questionArgs names the question only; its text stays in Redis, which
// expires, never in the jobs table.
type questionArgs struct {
	QuestionID uuid.UUID `json:"questionId" river:"unique"`
}

// Kind implements river.JobArgs.
func (questionArgs) Kind() string { return QuestionKind }

// InsertOpts implements river.JobArgsWithInsertOpts: one attempt, as its
// search waits only seconds for the answer.
func (questionArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: SearchQueueName, MaxAttempts: 1, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

// EnqueueQuestion implements assistant.QuestionQueue.
func (q *QuestionQueue) EnqueueQuestion(ctx context.Context, id uuid.UUID) error {
	if err := q.Insert(ctx, questionArgs{QuestionID: id}, nil); err != nil {
		return fmt.Errorf("insert question job: %w", err)
	}
	return nil
}

// Questions is what the worker needs to embed a relayed question.
type Questions interface {
	AnswerQuestion(ctx context.Context, id uuid.UUID) error
	Timeout() time.Duration
}

// QuestionWorker works question jobs.
type QuestionWorker struct {
	river.WorkerDefaults[questionArgs]
	questions Questions
}

// NewQuestionWorker returns the worker of question jobs.
func NewQuestionWorker(questions Questions) *QuestionWorker {
	return &QuestionWorker{questions: questions}
}

// Work implements river.Worker.
func (w *QuestionWorker) Work(ctx context.Context, job *river.Job[questionArgs]) error {
	return w.questions.AnswerQuestion(ctx, job.Args.QuestionID)
}

// Timeout implements river.Worker.
func (w *QuestionWorker) Timeout(*river.Job[questionArgs]) time.Duration {
	return w.questions.Timeout()
}
