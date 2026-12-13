// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package jobs

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/queue"
	taskjobs "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tasks/jobs"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/answers"
)

// SweepName is the periodic task that closes answers left open.
const SweepName = "assistant.sweep"

// RescueMargin is how long past its timeout River takes a running job for
// stuck (rho-kit's periodic registry): an answer older than its attempts
// with this margin each has had every chance to close.
const RescueMargin = time.Minute

// StaleAfter is the age past which an open answer whose job is gone is
// stuck: every attempt of its job had its timeout and River's rescue.
func StaleAfter(timeout time.Duration) time.Duration {
	return queue.MaxAttempts * (timeout + RescueMargin)
}

// Stale lists open answers opened before a time; the chat service
// answers it.
type Stale interface {
	StaleAnswers(ctx context.Context, t time.Time) ([]answers.OpenAnswer, error)
}

// Live reports which of the replies a job still works on or will.
type Live interface {
	Live(ctx context.Context, replyIDs []uuid.UUID) (map[uuid.UUID]bool, error)
}

// Sweeper closes as failed the answers left open longer than after with
// no live job: a job that crashed past its last attempt, or was lost with
// a database restored from a backup. A job that waits (a busy person's,
// snoozed) is live, however old its answer is.
type Sweeper struct {
	Stale   Stale
	Live    Live
	Answers interface {
		Abandon(ctx context.Context, j chat.AnswerJob) error
	}
	After time.Duration
	Now   func() time.Time
}

// Sweep closes the stuck answers it finds and returns how many.
func (s Sweeper) Sweep(ctx context.Context) (int, error) {
	open, err := s.Stale.StaleAnswers(ctx, s.Now().Add(-s.After))
	if err != nil || len(open) == 0 {
		return 0, err
	}
	ids := make([]uuid.UUID, len(open))
	for i, a := range open {
		ids[i] = a.ReplyID
	}
	live, err := s.Live.Live(ctx, ids)
	if err != nil {
		return 0, err
	}
	closed := 0
	var errs []error
	for _, a := range open {
		if live[a.ReplyID] {
			continue
		}
		if err := s.Answers.Abandon(ctx, chat.AnswerJob{ReplyID: a.ReplyID, AssistantID: a.AssistantID}); err != nil {
			errs = append(errs, err)
			continue
		}
		closed++
	}
	return closed, errors.Join(errs...)
}

// Live implements Live on River's jobs: an answer's own job, or the job
// that follows the long job of a connector its answer shows; both name
// the reply as replyId.
func (q *AnswerQueue) Live(ctx context.Context, replyIDs []uuid.UUID) (map[uuid.UUID]bool, error) {
	return q.LiveOf(ctx, []string{AnswerKind, taskjobs.LongJobKind}, "replyId", replyIDs)
}
