// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package jobs is the answering part's adapter on River
// (docs/adr/0007-redis-and-postgres.md): chat enqueues the answer to a
// mention and the observer's reading of a new message in the message's
// transaction, a stop in its own (AnswerQueue); Worker, ObserveWorker and
// StopWorker hand them to the answering.Answerer, and Sweeper closes the
// answers left open.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/queue"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs/admission"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
)

// answerArgs is the job of one answer. A job is unique by its reply and
// the confirmation it resumes after, so it is enqueued once for each; the Answerer leaves a closed answer alone, so a
// job River runs again after a crash answers once.
type answerArgs struct {
	ReplyID      uuid.UUID `json:"replyId" river:"unique"`
	MessageID    uuid.UUID `json:"messageId"`
	ChannelID    uuid.UUID `json:"channelId"`
	ThreadRootID uuid.UUID `json:"threadRootId"`
	AssistantID  uuid.UUID `json:"assistantId"`
	RequestedBy  uuid.UUID `json:"requestedBy"`
	// KeyID is the API key RequestedBy asked with (chat.AnswerJob.KeyID).
	KeyID uuid.UUID   `json:"keyId,omitzero"`
	Asked chat.Asking `json:"asked"`
	// Confirmation names the decided confirmation a job resumes after; zero
	// for the first job. It is part of the job's uniqueness, so each
	// decision enqueues the answer once more.
	Confirmation uuid.UUID `json:"confirmation,omitzero" river:"unique"`
	// Wake is what an answer no message asked for does: a follow-up's or
	// a task's instruction (chat.WakeAssistant).
	Wake *wakes.Wake `json:"wake,omitzero"`
	// AgentDepth is the run's place in a chain of agents
	// (chat.AnswerJob.AgentDepth).
	AgentDepth int `json:"agentDepth,omitzero"`
}

// AnswerKind is the River kind of an answer's job; a job event of any
// other kind, the periodic sweep's say, is not an answer.
const AnswerKind = "assistant.answer"

// Kind implements river.JobArgs.
func (answerArgs) Kind() string { return AnswerKind }

// InsertOpts implements river.JobArgsWithInsertOpts.
func (answerArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: queue.Name, MaxAttempts: queue.MaxAttempts, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

func (a answerArgs) job() chat.AnswerJob {
	return chat.AnswerJob{
		ReplyID: a.ReplyID, MessageID: a.MessageID, ChannelID: a.ChannelID, ThreadRootID: a.ThreadRootID,
		AssistantID: a.AssistantID, RequestedBy: a.RequestedBy, KeyID: a.KeyID, Asked: a.Asked, Confirmation: a.Confirmation, Wake: a.Wake, AgentDepth: a.AgentDepth,
	}
}

// argsOf is the job of j, resuming after confirmationID unless zero.
func argsOf(j chat.AnswerJob, confirmationID uuid.UUID) answerArgs {
	return answerArgs{
		ReplyID: j.ReplyID, MessageID: j.MessageID, ChannelID: j.ChannelID, ThreadRootID: j.ThreadRootID, AssistantID: j.AssistantID,
		RequestedBy: j.RequestedBy, KeyID: j.KeyID, Asked: j.Asked, Confirmation: confirmationID, Wake: j.Wake, AgentDepth: j.AgentDepth,
	}
}

// AnswerQueue enqueues answers, observations and stops on the shared River
// client; it implements chat's postgres.AnswerQueue.
type AnswerQueue struct {
	*queue.Client
	// Grants is the api's: a person's mention or direct message queued
	// there grants its run the modules' tools of answers. The work role's
	// queue has none, so an assistant's mention of another grants nothing.
	Grants Granter
	// GrantFor is how long a grant lasts: the longest an answer stays
	// open (runs.Limits.StaleAnswerAfter).
	GrantFor time.Duration
}

// Granter writes a run's grant in the transaction that queues its job.
type Granter interface {
	PutToolGrantTx(ctx context.Context, runID uuid.UUID, g runs.ToolGrant, at time.Time) error
	ExtendToolGrantTx(ctx context.Context, runID uuid.UUID, until time.Time) error
	// WakeGrantTx is what the run a follow-up or task itemID wakes may
	// be granted, false for nothing.
	WakeGrantTx(ctx context.Context, itemID uuid.UUID) (runs.ToolGrant, bool, error)
}

// EnqueueTx inserts j's job in tx, with its run's grant on the api.
func (q *AnswerQueue) EnqueueTx(ctx context.Context, tx pgx.Tx, j chat.AnswerJob) error {
	err := q.InsertTx(ctx, tx, argsOf(j, uuid.UUID{}), nil)
	if err != nil {
		return fmt.Errorf("insert answer job: %w", err)
	}
	if q.Grants == nil {
		return nil
	}
	g, ok, err := q.grantOf(ctx, tx, j)
	if err != nil || !ok {
		return err
	}
	now := time.Now()
	g.ExpiresAt = now.Add(q.GrantFor)
	if err := q.Grants.PutToolGrantTx(ctx, j.ReplyID, g, now); err != nil {
		return fmt.Errorf("grant the answer's tools: %w", err)
	}
	return nil
}

// grantOf is the grant of j's run: the modules' tools of answers, as the
// key the person asked with may use them, when a person asked (a mention,
// a direct message) or set a follow-up or a task through a run that had
// such a grant (Granter.WakeGrantTx), where that grant says (wakePlace);
// for a workflow's step, its owner's without a key, unattended; none for
// any other answer. A grant for a message a workflow's run posted, or for
// its step, names the workflow and the run's depth.
func (q *AnswerQueue) grantOf(ctx context.Context, tx pgx.Tx, j chat.AnswerJob) (runs.ToolGrant, bool, error) {
	place := tools.PlaceOf(j.Asked)
	switch {
	case place == "":
		return runs.ToolGrant{}, false, nil
	case j.Asked == chat.AskedByWorkflow:
		// The workflows module asked in the api for the workflow's owner, as
		// they are now (no key): a woken run nobody waits on.
		if j.Wake == nil || j.Wake.Kind != wakes.WakeWorkflow {
			return runs.ToolGrant{}, false, nil
		}
		return runs.ToolGrant{
			RequestedBy: j.RequestedBy, AssistantID: j.AssistantID, ChannelID: j.ChannelID, Place: place, Woken: true, PersonSet: true,
			WorkflowID: j.Wake.WorkflowID, RunDepth: j.Wake.RunDepth,
		}, true, nil
	case j.Wake == nil:
		return runs.ToolGrant{
			RequestedBy: j.RequestedBy, AssistantID: j.AssistantID, ChannelID: j.ChannelID,
			Place: place, MessageID: j.MessageID, KeyID: j.KeyID, WorkflowID: j.Run.WorkflowID, RunDepth: j.Run.Depth,
		}, true, nil
	case j.Wake.Kind != wakes.WakeFollowUp && j.Wake.Kind != wakes.WakeTask:
		return runs.ToolGrant{}, false, nil
	}
	g, ok, err := q.Grants.WakeGrantTx(ctx, j.Wake.ItemID)
	if err != nil || !ok || g.RequestedBy != j.RequestedBy || g.AssistantID != j.AssistantID {
		return runs.ToolGrant{}, false, err
	}
	g.ChannelID, g.Place = j.ChannelID, wakePlace(g.Place)
	return g, true, nil
}

// wakePlace is where a wake answers, from the grant of the run that set it
// (setting), which the api wrote, never from the task's asking, which the
// work role wrote: shared when that run answered a mention; the person's
// direct conversation with the assistant otherwise, where the run that set
// it answered and the person's own task answers.
func wakePlace(setting runs.GrantPlace) runs.GrantPlace {
	if setting == runs.PlaceMentions {
		return runs.PlaceMentions
	}
	return runs.PlaceAnswers
}

// ResumeTx inserts in tx the job of j's answer once more, after the
// person decided its confirmation; it implements the postgres store's
// ResumeQueue.
func (q *AnswerQueue) ResumeTx(ctx context.Context, tx pgx.Tx, j chat.AnswerJob, confirmationID uuid.UUID) error {
	err := q.InsertTx(ctx, tx, argsOf(j, confirmationID), nil)
	if err != nil {
		return fmt.Errorf("insert resumed answer job: %w", err)
	}
	// The answer runs again: on the api, its grant lasts as long once more
	// (a run without one has nothing to extend).
	if q.Grants == nil || tools.PlaceOf(j.Asked) == "" {
		return nil
	}
	if err := q.Grants.ExtendToolGrantTx(ctx, j.ReplyID, time.Now().Add(q.GrantFor)); err != nil {
		return fmt.Errorf("extend the answer's grant: %w", err)
	}
	return nil
}

// Answerer is what the worker needs of assistant.Answerer.
type Answerer interface {
	Answer(ctx context.Context, j chat.AnswerJob) error
	Abandon(ctx context.Context, j chat.AnswerJob) error
	Timeout() time.Duration
}

// Worker works answer jobs.
type Worker struct {
	river.WorkerDefaults[answerArgs]
	answers Answerer
	// busyWait is how long a job waits whose person has too many runs going.
	busyWait time.Duration
}

// NewWorker returns the worker of answer jobs; a job of a person with
// too many runs going waits busyWait and tries again.
func NewWorker(answers Answerer, busyWait time.Duration) *Worker {
	return &Worker{answers: answers, busyWait: busyWait}
}

// Work implements river.Worker.
func (w *Worker) Work(ctx context.Context, job *river.Job[answerArgs]) error {
	err := w.answers.Answer(ctx, job.Args.job())
	switch {
	case err == nil:
		return nil
	case errors.Is(err, runs.ErrBusy), errors.Is(err, runs.ErrNotYet):
		return river.JobSnooze(w.busyWait)
	case admission.Interrupted(ctx, err):
		// Not an attempt that failed: River hands it to the next client
		// that works the queue, without counting it.
		return river.JobSnooze(0)
	case job.Attempt >= job.MaxAttempts:
		return errors.Join(err, w.answers.Abandon(context.WithoutCancel(ctx), job.Args.job()))
	default:
		return err
	}
}

// Timeout implements river.Worker: a run's time and the writes around it.
func (w *Worker) Timeout(*river.Job[answerArgs]) time.Duration { return w.answers.Timeout() }
