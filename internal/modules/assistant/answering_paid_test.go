// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// keys pays with key, unless it refuses with problem or fails with err,
// and counts what each key was charged.
type keys struct {
	runs.Billing
	key     uuid.UUID
	problem chat.AnswerProblem
	err     error
	charged map[uuid.UUID]float64
}

func (k *keys) Charge(_ context.Context, b runs.Bill) (runs.Charge, chat.AnswerProblem, error) {
	if k.err != nil || k.problem != "" {
		return runs.Charge{}, k.problem, k.err
	}
	return runs.Charge{Payer: runs.PayerOrganization, KeyID: k.key, KeyScope: runs.ScopeOrganization, PersonID: b.PersonID, At: b.At}, "", nil
}

func (k *keys) Settle(_ context.Context, c runs.Charge, cost float64) { k.charged[c.KeyID] += cost }

// The first call of an answer, 0.25 dollars, was paid by a key when a
// crash cut the answer off: whatever comes next, that key is charged it,
// once, and later calls are their own payer's.
func TestWhatACutOffRunUsedIsItsOwnKeys(t *testing.T) {
	for name, tc := range map[string]struct {
		next   func(a *rig, k *keys, j chat.AnswerJob)
		first  float64
		second float64
	}{
		"the same key goes on": {func(a *rig, _ *keys, j chat.AnswerJob) { a.answer(j) }, 0.5, 0},
		"another key goes on": {func(a *rig, k *keys, j chat.AnswerJob) {
			k.key = second
			a.answer(j)
		}, 0.25, 0.25},
		"billing refuses": {func(a *rig, k *keys, j chat.AnswerJob) {
			k.problem = chat.ProblemFailed
			a.answer(j)
		}, 0.25, 0},
		"billing fails until the job gives up": {func(a *rig, k *keys, j chat.AnswerJob) {
			k.err = errors.New("database gone")
			if err := a.answerer().Answer(a.t.Context(), j); !errors.Is(err, k.err) {
				a.t.Errorf("without billing: %v", err)
			}
			a.abandon(j)
		}, 0.25, 0},
		"the assistant is disabled": {func(a *rig, _ *keys, j chat.AnswerJob) {
			if _, err := a.service.SetDisabled(a.admin, a.helper.ID, true); err != nil {
				a.t.Fatal(err)
			}
			a.answer(j)
		}, 0.25, 0},
		"someone stops it and the sweep runs during the next call": {func(a *rig, _ *keys, j chat.AnswerJob) {
			a.now = a.now.Add(a.limits.StaleAnswerAfter + time.Second)
			a.onRound(1, func() {
				a.stopAnswer(j)
				a.sweep()
			})
			a.answer(j)
		}, 0.5, 0},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAnswers(t)
			k := &keys{Billing: a.bills, key: uuid.NewV7(), charged: map[uuid.UUID]float64{}}
			first := k.key
			a.billing = k
			a.writer.Usage = runs.Usage{Model: "m", CostUSD: 0.25}
			j := a.askIn(a.general, "please react")
			a.reactTo(j)
			a.onRound(1, func() { panic(errCrash) })
			a.crash(a.answerer(), j)
			tc.next(a, k, j)
			run, _ := a.runs.Recorded(j.ReplyID)
			if k.charged[first] != tc.first || k.charged[second] != tc.second || run.Usage.CostUSD != tc.first+tc.second {
				t.Errorf("the keys were charged %v (first %s), the run cost %v", k.charged, first, run.Usage.CostUSD)
			}
			if got := a.reply(j).Answer; got.Open() || got.State != run.State {
				t.Errorf("answer %+v, run %+v", got, run)
			}
		})
	}
}

var second = uuid.NewV7()

func (a *rig) abandon(j chat.AnswerJob) {
	a.t.Helper()
	if err := a.answerer().Abandon(a.t.Context(), j); err != nil {
		a.t.Fatal(err)
	}
}

// A decision taken while its rounds cannot be kept is not taken: the job
// runs again and makes the call.
func TestAYesIsTakenWithItsRounds(t *testing.T) {
	a := newAnswers(t)
	j, spy := a.asksAfterReading()
	a.answer(j)
	a.confirm(j)
	resume := a.rules.Resumed()[0]
	a.runs.ProgressErr = errors.New("database gone")
	if err := a.answerer().Answer(t.Context(), resume); !errors.Is(err, a.runs.ProgressErr) || a.latest(j).ResumedBy != "" {
		t.Fatalf("%v, taken by %q", err, a.latest(j).ResumedBy)
	}
	a.runs.ProgressErr = nil
	a.answer(resume)
	a.cost(j, spy, 0.75)
	if got := a.reply(j).Answer; got.State != chat.AnswerDone || a.called("react") != 1 {
		t.Errorf("answer %+v, react ran %d times", got, a.called("react"))
	}
}

// cutAtTheEnd is the chat service of a process that is gone as it closes
// an answer: before the write, or right after it.
type cutAtTheEnd struct {
	chatParts
	written bool
}

func (c cutAtTheEnd) WriteAnswer(ctx context.Context, id uuid.UUID, text string, a chat.Answer) error {
	if a.State == chat.AnswerDone {
		if c.written {
			if err := c.chatParts.WriteAnswer(ctx, id, text, a); err != nil {
				return err
			}
		}
		panic(errCrash)
	}
	return c.chatParts.WriteAnswer(ctx, id, text, a)
}

// A crash as the answer closes loses the cost of no call: one that has to
// run again is paid as another call.
func TestACrashAtTheEndLosesNoCost(t *testing.T) {
	for name, tc := range map[string]struct {
		written bool
		calls   float64
	}{"before the answer closed": {false, 3}, "after it": {true, 2}} {
		t.Run(name, func(t *testing.T) {
			a := newAnswers(t)
			spy := &settled{Service: a.bills}
			a.billing = spy
			a.writer.Usage = runs.Usage{Model: "m", CostUSD: 0.25}
			j := a.askIn(a.general, "please react")
			a.reactTo(j)
			a.crash(a.answererOn(cutAtTheEnd{a.chats, tc.written}), j)
			a.answer(j)
			a.cost(j, spy, tc.calls*0.25)
			a.goneOn(j)
		})
	}
}

// A run that a crash cut off, and whose answer closed before it went on,
// ends with it, even when nothing it used is left to record; one that
// ended keeps how it did.
func TestACutOffRunEndsWithItsAnswer(t *testing.T) {
	for name, tc := range map[string]struct{ first, again bool }{
		"in its first call": {true, false}, "again after a round": {false, true},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAnswers(t)
			a.writer.Usage = runs.Usage{Model: "m", CostUSD: 0.25}
			j := a.askIn(a.general, "please react")
			a.reactTo(j)
			if tc.first {
				a.onRound(0, func() { panic(errCrash) })
				a.crash(a.answerer(), j)
			}
			if tc.again {
				for range 2 {
					a.onRound(1, func() { panic(errCrash) })
					a.crash(a.answerer(), j)
				}
			}
			a.stopAnswer(j)
			a.answer(j)
			if run, _ := a.runs.Recorded(j.ReplyID); run.State != chat.AnswerFailed || run.Problem != chat.ProblemCanceled || run.FinishedAt == nil {
				t.Errorf("the stopped answer's run %+v", run)
			}
		})
	}
	a := newAnswers(t)
	j := a.askIn(a.general, "hello")
	a.answer(j)
	a.answer(j)
	if run, _ := a.runs.Recorded(j.ReplyID); run.State != chat.AnswerDone {
		t.Errorf("a finished run, its job run again: %+v", run)
	}
}
