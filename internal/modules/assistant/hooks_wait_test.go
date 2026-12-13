// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// waitingForDecision has the answer of a call react asks ada to confirm
// wait, and ada confirm it; it returns the answer's job and the decision's.
func (a *rig) waitingForDecision() (asked, decided chat.AnswerJob) {
	a.t.Helper()
	a.rule(hooks.ScopeOrganization, uuid.UUID{}, hooks.ActionConfirm, "react")
	j := a.askIn(a.general, "please react")
	a.reactTo(j)
	a.answer(j)
	c, err := a.rules.Latest(a.t.Context(), j.ReplyID)
	if err != nil {
		a.t.Fatal(err)
	}
	if _, err := a.decider().Decide(a.ada, c.ID, c.Call.Hash(), true, false, nil); err != nil {
		a.t.Fatal(err)
	}
	return j, a.rules.Resumed()[0]
}

// A decision's job that took the call and failed before the answer began
// to write leaves it waiting; run again, it closes the answer as failed
// and runs nothing.
func TestAResumeThatFailedBeforeWritingClosesTheAnswer(t *testing.T) {
	a := newAnswers(t)
	j, resume := a.waitingForDecision()
	a.runs.StartErr = errors.New("database gone")
	if err := a.answerer().Answer(t.Context(), resume); err == nil {
		t.Fatal("the failed start went unnoticed")
	}
	if got := a.reply(j); got.Answer.State != chat.AnswerWaiting {
		t.Fatalf("answer %+v", got.Answer)
	}
	a.answer(resume)
	if got := a.reply(j); got.Answer.State != chat.AnswerFailed || a.called("react") != 0 {
		t.Errorf("answer %+v, react ran %d times", got.Answer, a.called("react"))
	}
}

// A decision whose answer was closed meanwhile drops the kept rounds, and
// the sweep drops those of a decided call nobody resumed once the answer
// can no longer be resumed.
func TestADecidedCallKeepsNoRoundsPastItsAnswer(t *testing.T) {
	a := newAnswers(t)
	j, resume := a.waitingForDecision()
	if err := a.answerer().Abandon(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	a.answer(resume)
	if c, _ := a.rules.Latest(t.Context(), j.ReplyID); len(c.Turns) != 0 {
		t.Errorf("closed answer's decision kept %d rounds", len(c.Turns))
	}

	b := newAnswers(t)
	k, _ := b.waitingForDecision()
	b.now = b.now.Add(time.Minute)
	if _, err := b.answerer().ExpireWaiting(t.Context()); err != nil {
		t.Fatal(err)
	}
	if c, _ := b.rules.Latest(t.Context(), k.ReplyID); len(c.Turns) == 0 {
		t.Fatal("the sweep dropped the rounds of a call its job still resumes")
	}
	b.now = b.now.Add(b.limits.StaleAnswerAfter)
	if _, err := b.answerer().ExpireWaiting(t.Context()); err != nil {
		t.Fatal(err)
	}
	if c, _ := b.rules.Latest(t.Context(), k.ReplyID); len(c.Turns) != 0 {
		t.Errorf("a stale decision kept %d rounds", len(c.Turns))
	}
}

// The decision's job waits for the run that asked only as long as that
// run can last; then it closes the answer.
func TestTheDecisionsJobStopsWaitingForAGoneRun(t *testing.T) {
	a := newAnswers(t)
	a.rule(hooks.ScopeOrganization, uuid.UUID{}, hooks.ActionConfirm, "react")
	j := a.askIn(a.general, "please react")
	a.reactTo(j)
	if err := a.answererOn(a.confirmOnWait(j, errors.New("database gone"))).Answer(t.Context(), j); err == nil {
		t.Fatal("the failed wait went unnoticed")
	}
	resume := a.rules.Resumed()[0]
	if err := a.answerer().Answer(t.Context(), resume); !errors.Is(err, runs.ErrNotYet) {
		t.Fatalf("the decision's job while the run may go on: %v", err)
	}
	a.now = a.now.Add(a.limits.StaleAnswerAfter + time.Second)
	a.answer(resume)
	if got := a.reply(j); got.Answer.State != chat.AnswerFailed || a.called("react") != 0 {
		t.Errorf("answer %+v, react ran %d times", got.Answer, a.called("react"))
	}
}
