// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// A stop of the work role cancels the job's context while the model
// writes: the answer stays open, the call made so far is settled once,
// and the job, run again, answers it.
func TestAnAnswerAStopCutsOffResumes(t *testing.T) {
	a := newAnswers(t)
	spy := &settled{Service: a.bills}
	a.billing = spy
	a.writer.Pieces = []string{"one ", "two"}
	j := a.ask(mention(a.helper.ID)+" hi", uuid.UUID{})
	ctx, stop := context.WithCancel(t.Context())
	a.writer.Each = stop
	err := a.answerer().Answer(ctx, j)
	if !errors.Is(err, runs.ErrInterrupted) {
		t.Fatalf("the stopped run: %v", err)
	}
	if got := a.reply(j); !got.Answer.Open() {
		t.Errorf("the stopped answer closed: %+v", got.Answer)
	}
	if len(spy.costs) != 1 {
		t.Errorf("settled %v, want once", spy.costs)
	}
	a.writer.Each = nil
	if err := a.answerer().Answer(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	if got := a.reply(j); got.Answer.State != chat.AnswerDone || len(spy.costs) != 2 {
		t.Errorf("the run again: %+v, settled %v", got.Answer, spy.costs)
	}
}
