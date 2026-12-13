// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package jobs

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

type questions struct{ answered []uuid.UUID }

func (q *questions) AnswerQuestion(_ context.Context, id uuid.UUID) error {
	q.answered = append(q.answered, id)
	return nil
}

func (*questions) Timeout() time.Duration { return time.Second }

func TestAQuestionIsAnsweredOnceOnItsOwnQueue(t *testing.T) {
	if opts := (questionArgs{}).InsertOpts(); opts.Queue != SearchQueueName || opts.MaxAttempts != 1 || !opts.UniqueOpts.ByArgs {
		t.Errorf("insert options %+v", opts)
	}
	q := &questions{}
	w := NewQuestionWorker(q)
	id := uuid.NewV7()
	err := w.Work(t.Context(), &river.Job[questionArgs]{JobRow: &rivertype.JobRow{Attempt: 1, MaxAttempts: 1}, Args: questionArgs{QuestionID: id}})
	if err != nil {
		t.Fatal(err)
	}
	if len(q.answered) != 1 || q.answered[0] != id || w.Timeout(nil) != time.Second {
		t.Errorf("answered %v", q.answered)
	}
}
