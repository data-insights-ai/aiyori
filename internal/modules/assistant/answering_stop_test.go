// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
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

// doneRuns fail once their context ended, as PostgreSQL does.
type doneRuns struct{ *assistanttest.Runs }

func (r doneRuns) FinishRun(ctx context.Context, run runs.Run) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return r.Runs.FinishRun(ctx, run)
}

// A stop of the work role while an observer decides decides nothing: the
// call is recorded and paid, and the job, run again, decides.
func TestADecisionAStopCutsOffIsMadeAgain(t *testing.T) {
	o := newObserved(t, `{"act":"react","emoji":"👍"}`)
	spy := &settled{Service: o.bills}
	o.billing = spy
	j := o.say("The release is out.")
	ctx, stop := context.WithCancel(t.Context())
	stop()
	o.decider.stall = true
	o.writer.Estimated = runs.Usage{InputTokens: 100, CostUSD: 0.0001}
	if err := o.observerOn(doneRuns{o.runs}).Observe(ctx, j); !errors.Is(err, runs.ErrInterrupted) {
		t.Fatalf("the stopped decision: %v", err)
	}
	if run, ok := o.runs.Recorded(j.DecisionID); !ok || run.Usage.CostUSD != 0.0001 || len(spy.costs) != 1 || o.reacted(j.MessageID) {
		t.Errorf("run %+v, settled %v", run, spy.costs)
	}
	o.decider.stall = false
	o.observe(j)
	if run, _ := o.runs.Recorded(j.DecisionID); run.State != chat.AnswerDone || !o.reacted(j.MessageID) || len(spy.costs) != 2 {
		t.Errorf("the job again: %+v, settled %v", run, spy.costs)
	}
}
