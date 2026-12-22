// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// overlapping is the chat service on which something happens the moment
// an answer began to wait, before the run that asked goes on.
type overlapping struct {
	chatParts
	then func()
}

func (o overlapping) WriteAnswer(ctx context.Context, id uuid.UUID, text string, a chat.Answer) error {
	err := o.chatParts.WriteAnswer(ctx, id, text, a)
	if err == nil && a.State == chat.AnswerWaiting {
		o.then()
	}
	return err
}

// asksAfterReading scripts an answer of three calls at 0.25 dollars each:
// it reads, asks for a confirmation and ends. It returns its job and what
// its key was charged.
func (a *rig) asksAfterReading() (chat.AnswerJob, *settled) {
	a.t.Helper()
	spy := &settled{Service: a.bills}
	a.billing = spy
	a.writer.Usage = runs.Usage{Model: "m", CostUSD: 0.25}
	a.rule(hooks.ScopeOrganization, uuid.UUID{}, hooks.ActionConfirm, "react")
	j := a.askIn(a.general, "please react")
	a.writer.Rounds = []assistanttest.Round{
		{Calls: []runs.ToolCall{{ID: "r", Name: "read_thread", Input: map[string]any{"message": j.MessageID.String()}}}},
		{Calls: []runs.ToolCall{{ID: "c", Name: "react", Input: map[string]any{"message": j.MessageID.String(), "emoji": "👍"}}}},
	}
	return j, spy
}

// cost checks that j's run holds want dollars, that its key was charged
// the same, and that nothing of the run is kept.
func (a *rig) cost(j chat.AnswerJob, spy *settled, want float64) {
	a.t.Helper()
	charged := 0.0
	for _, c := range spy.costs {
		charged += c
	}
	if run, _ := a.runs.Recorded(j.ReplyID); run.Usage.CostUSD != want || charged != want {
		a.t.Errorf("the run cost %v, its key was charged %v, want %v", run.Usage.CostUSD, charged, want)
	}
	if _, err := a.runs.Progress(a.t.Context(), j.ReplyID); !errors.Is(err, assistant.ErrNotFound) {
		a.t.Errorf("its rounds are still kept: %v", err)
	}
}

// The person says yes the moment the answer waits, and its job runs before
// the run that asked is over: each call is paid once.
func TestADecisionThatOvertakesTheRunIsPaidOnce(t *testing.T) {
	a := newAnswers(t)
	j, spy := a.asksAfterReading()
	next := func() { a.confirm(j); a.answer(a.rules.Resumed()[0]) }
	if err := a.answererOn(overlapping{a.chats, next}).Answer(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	a.cost(j, spy, 0.75)
	if got := a.reply(j).Answer; got.State != chat.AnswerDone || a.called("react") != 1 {
		t.Errorf("answer %+v, react ran %d times", got, a.called("react"))
	}
}

// The run that asked ends while the decision's job is under way, which a
// stop then cuts off before the call: the rounds that job kept, and with
// them the yes, are still there.
func TestTheRunThatAskedLeavesTheNextOnesRounds(t *testing.T) {
	a := newAnswers(t)
	j, spy := a.asksAfterReading()
	next := func() {
		a.confirm(j)
		ctx, stop := context.WithCancel(t.Context())
		err := a.answererOn(stopping{a.chats, stop}).Answer(ctx, a.rules.Resumed()[0])
		if !errors.Is(err, runs.ErrInterrupted) {
			t.Errorf("the stopped resume: %v", err)
		}
	}
	if err := a.answererOn(overlapping{a.chats, next}).Answer(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	resume := j
	resume.Confirmation = a.latest(j).ID
	a.answer(resume)
	a.cost(j, spy, 0.75)
	if got := a.reply(j).Answer; got.State != chat.AnswerDone || a.called("react") != 1 {
		t.Errorf("answer %+v, react ran %d times", got, a.called("react"))
	}
}

func (a *rig) latest(j chat.AnswerJob) runs.Confirmation {
	a.t.Helper()
	c, err := a.rules.Latest(a.t.Context(), j.ReplyID)
	if err != nil {
		a.t.Fatal(err)
	}
	return c
}

// unpayable cannot say who pays, once.
type unpayable struct {
	runs.Billing
	err error
}

func (u *unpayable) Charge(ctx context.Context, b runs.Bill) (runs.Charge, chat.AnswerProblem, error) {
	if err := u.err; err != nil {
		u.err = nil
		return runs.Charge{}, "", err
	}
	return u.Billing.Charge(ctx, b)
}

// unreadable cannot read the members of a channel, once.
type unreadable struct {
	chatParts
	err *error
}

func (u unreadable) Members(ctx context.Context, id uuid.UUID) ([]chat.Member, error) {
	if err := *u.err; err != nil {
		*u.err = nil
		return nil, err
	}
	return u.chatParts.Members(ctx, id)
}

// A database that is gone for a moment after a yes was taken does not end
// the answer: the job runs again and makes the call.
func TestAMomentWithoutTheDatabaseKeepsTheYes(t *testing.T) {
	gone := errors.New("database gone")
	for name, broken := range map[string]func(a *rig, resume chat.AnswerJob) error{
		"billing": func(a *rig, resume chat.AnswerJob) error {
			bills := a.billing
			defer func() { a.billing = bills }()
			a.billing = &unpayable{bills, gone}
			return a.answerer().Answer(a.t.Context(), resume)
		},
		"reading": func(a *rig, resume chat.AnswerJob) error {
			err := gone
			return a.answererOn(unreadable{a.chats, &err}).Answer(a.t.Context(), resume)
		},
	} {
		a := newAnswers(t)
		j, spy := a.asksAfterReading()
		a.answer(j)
		a.confirm(j)
		resume := a.rules.Resumed()[0]
		if err := broken(a, resume); !errors.Is(err, gone) || !a.reply(j).Answer.Open() {
			t.Fatalf("%s: %v, answer %+v", name, err, a.reply(j).Answer)
		}
		a.answer(resume)
		a.cost(j, spy, 0.75)
		if got := a.reply(j).Answer; got.State != chat.AnswerDone || a.called("react") != 1 {
			t.Errorf("%s: answer %+v, react ran %d times", name, got, a.called("react"))
		}
	}
}

// However an answer ends whose run a crash cut off as it began to wait,
// what it used is recorded and charged once and its rounds go.
func TestEveryEndOfACutOffAnswerIsPaid(t *testing.T) {
	for name, end := range map[string]func(a *rig, j chat.AnswerJob){
		"nobody decides": func(a *rig, _ chat.AnswerJob) {
			a.now = a.now.Add(a.limits.ConfirmFor)
			a.sweep()
		},
		"the decision waits for a run that is gone": func(a *rig, j chat.AnswerJob) {
			a.confirm(j)
			a.now = a.now.Add(a.limits.StaleAnswerAfter + time.Second)
			a.answer(a.rules.Resumed()[0])
		},
		"someone stops it": func(a *rig, j chat.AnswerJob) {
			a.stopAnswer(j)
			a.now = a.now.Add(a.limits.StaleAnswerAfter + time.Second)
			a.sweep()
		},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAnswers(t)
			j, spy := a.asksAfterReading()
			a.runs.OnFinish = func() { panic(errCrash) }
			a.crash(a.answerer(), j)
			a.runs.OnFinish = nil
			end(a, j)
			if a.reply(j).Answer.Open() {
				t.Fatalf("the answer is open: %+v", a.reply(j).Answer)
			}
			a.cost(j, spy, 0.25)
			a.sweep()
			a.cost(j, spy, 0.25)
		})
	}
}

// The sweep leaves the rounds of an answer that is still open: its job
// waits, however long, and goes on after them.
func TestTheSweepLeavesAnOpenAnswersRounds(t *testing.T) {
	a := newAnswers(t)
	j := a.askIn(a.general, "please react")
	a.reactTo(j)
	a.onRound(1, func() { panic(errCrash) })
	a.crash(a.answerer(), j)
	a.now = a.now.Add(a.limits.StaleAnswerAfter + time.Second)
	a.sweep()
	a.answer(j)
	a.goneOn(j)
}

func (a *rig) sweep() {
	a.t.Helper()
	if _, err := a.answerer().ExpireWaiting(a.t.Context()); err != nil {
		a.t.Fatal(err)
	}
}

// stopAnswer has ada stop j's answer, and the work role do what follows.
func (a *rig) stopAnswer(j chat.AnswerJob) {
	a.t.Helper()
	if _, err := a.chats.StopAnswer(a.ada, j.ReplyID, chat.ProblemCanceled); err != nil {
		a.t.Fatal(err)
	}
	for _, s := range a.chatStore.Stops() {
		if err := a.answerer().Stop(a.t.Context(), s); err != nil {
			a.t.Fatal(err)
		}
	}
}
