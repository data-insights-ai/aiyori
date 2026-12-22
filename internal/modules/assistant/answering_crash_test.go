// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/answering"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs/progress"
)

// errCrash ends the work role's process where it is raised.
var errCrash = errors.New("the process is gone")

// crash runs j until errCrash is raised: nothing after it is done, as
// when the process is killed.
func (a *rig) crash(answerer *answering.Answerer, j chat.AnswerJob) {
	a.t.Helper()
	defer func() {
		if err, ok := recover().(error); !ok || !errors.Is(err, errCrash) {
			a.t.Fatalf("the run ended with %v, want a crash", err)
		}
	}()
	err := answerer.Answer(a.t.Context(), j)
	a.t.Fatalf("the run went on: %v", err)
}

// onRound has the writer do what do does in the call after round rounds.
func (a *rig) onRound(round int, do func()) {
	a.writer.OnCall = func(c runs.Call) error {
		if len(c.Turns) == round {
			a.writer.OnCall = nil
			do()
		}
		return nil
	}
}

// confirm has ada confirm the pending call of j's answer.
func (a *rig) confirm(j chat.AnswerJob) {
	a.t.Helper()
	c, err := a.rules.Latest(a.t.Context(), j.ReplyID)
	if err != nil {
		a.t.Fatal(err)
	}
	if _, err := a.decider().Decide(a.ada, c.ID, c.Call.Hash(), true, false, nil); err != nil {
		a.t.Fatal(err)
	}
}

// goneOn checks that the answer of j ended with its reaction made once,
// which its last model call reads, and that nothing of its run is kept.
func (a *rig) goneOn(j chat.AnswerJob) {
	a.t.Helper()
	if n := a.called("react"); n != 1 || !a.reacted(j.MessageID) {
		a.t.Errorf("react ran %d times", n)
	}
	calls := a.writer.Calls()
	if turns := calls[len(calls)-1].Turns; len(turns) != 1 || len(turns[0].Results) != 1 || turns[0].Results[0].IsError {
		a.t.Errorf("the model reads %+v", turns)
	}
	if got := a.reply(j).Answer; got.State != chat.AnswerDone {
		a.t.Errorf("answer %+v", got)
	}
	if _, err := a.runs.Progress(a.t.Context(), j.ReplyID); !errors.Is(err, assistant.ErrNotFound) {
		a.t.Errorf("its rounds are still kept: %v", err)
	}
}

// A stop of the work role after a round whose tool acted: the job, run
// again, goes on after that round and does not act twice.
func TestAStopAfterAToolActedDoesNotRepeatIt(t *testing.T) {
	a := newAnswers(t)
	j := a.askIn(a.general, "please react")
	a.reactTo(j)
	ctx, stop := context.WithCancel(t.Context())
	a.onRound(1, stop)
	if err := a.answerer().Answer(ctx, j); !errors.Is(err, runs.ErrInterrupted) {
		t.Fatalf("the stopped run: %v", err)
	}
	a.answer(j)
	a.goneOn(j)
}

// A crash records nothing: the job that goes on pays for what the calls
// before it used, once.
func TestACrashAfterAToolActedDoesNotRepeatIt(t *testing.T) {
	a := newAnswers(t)
	a.writer.Usage = runs.Usage{Model: "m", CostUSD: 0.25}
	j := a.askIn(a.general, "please react")
	a.reactTo(j)
	a.onRound(1, func() { panic(errCrash) })
	a.crash(a.answerer(), j)
	a.answer(j)
	a.goneOn(j)
	if run, _ := a.runs.Recorded(j.ReplyID); run.Usage.CostUSD != 0.5 {
		t.Errorf("the run cost %v, want both calls' 0.5", run.Usage.CostUSD)
	}
}

// crashing is the chat service whose process ends as a reaction was made.
type crashing struct{ chatParts }

func (c crashing) React(ctx context.Context, id uuid.UUID, emoji string) error {
	if err := c.chatParts.React(ctx, id, emoji); err != nil {
		return err
	}
	panic(errCrash)
}

// A crash while a tool acted leaves unknown whether it did: the model is
// told so, and Aiyori does not make the call again.
func TestACallACrashCutOffIsToldNotRepeated(t *testing.T) {
	a := newAnswers(t)
	j := a.askIn(a.general, "please react")
	a.reactTo(j)
	a.crash(a.answererOn(crashing{a.chats}), j)
	a.answer(j)
	calls := a.writer.Calls()
	turns := calls[len(calls)-1].Turns
	if len(turns) != 1 || len(turns[0].Results) != 1 || !turns[0].Results[0].IsError || !strings.Contains(turns[0].Results[0].Content, "may have run") {
		t.Errorf("the model reads %+v", turns)
	}
	if n := a.called("react"); n != 0 || a.reply(j).Answer.State != chat.AnswerDone {
		t.Errorf("react ran again %d times, answer %+v", n, a.reply(j).Answer)
	}
}

// stopping is the chat service on which a stop comes as an answer begins
// to be written.
type stopping struct {
	chatParts
	stop func()
}

func (s stopping) WriteAnswer(ctx context.Context, replyID uuid.UUID, text string, a chat.Answer) error {
	if a.State == chat.AnswerWriting {
		s.stop()
		return ctx.Err()
	}
	return s.answersPart.WriteAnswer(ctx, replyID, text, a)
}

// A stop between a person's yes and the call it allows does not lose the
// yes: the job, run again, makes the call.
func TestAnApprovedCallAStopCutOffStillRuns(t *testing.T) {
	a := newAnswers(t)
	a.rule(hooks.ScopeOrganization, uuid.UUID{}, hooks.ActionConfirm, "react")
	j := a.askIn(a.general, "please react")
	a.reactTo(j)
	a.answer(j)
	a.confirm(j)
	resume := a.rules.Resumed()[0]
	ctx, stop := context.WithCancel(t.Context())
	if err := a.answererOn(stopping{a.chats, stop}).Answer(ctx, resume); !errors.Is(err, runs.ErrInterrupted) {
		t.Fatalf("the stopped resume: %v", err)
	}
	a.answer(resume)
	a.goneOn(j)
}

// A call that acts does not run when its beginning cannot be kept.
func TestACallThatCannotBeKeptDoesNotRun(t *testing.T) {
	a := newAnswers(t)
	j := a.askIn(a.general, "please react")
	a.reactTo(j)
	a.runs.ProgressErr = errors.New("database gone")
	a.answer(j)
	if a.reacted(j.MessageID) {
		t.Error("it ran")
	}
	if got := a.reply(j).Answer; got.State != chat.AnswerDone {
		t.Errorf("answer %+v", got)
	}
}

// What an answer that closed meanwhile had used is recorded and its
// rounds are dropped, as are those a run's end left behind, in time.
func TestTheRoundsOfAnEndedAnswerGo(t *testing.T) {
	a := newAnswers(t)
	a.writer.Usage = runs.Usage{Model: "m", CostUSD: 0.25}
	j := a.askIn(a.general, "please react")
	a.reactTo(j)
	a.onRound(1, func() { panic(errCrash) })
	a.crash(a.answerer(), j)
	if err := a.answerer().Abandon(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	if _, err := a.runs.Progress(t.Context(), j.ReplyID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("kept: %v", err)
	}
	if run, _ := a.runs.Recorded(j.ReplyID); run.Usage.CostUSD != 0.25 || run.State != chat.AnswerFailed {
		t.Errorf("run %+v", run)
	}
	if err := a.runs.KeepProgress(t.Context(), progress.Kept{RunID: j.ReplyID, At: a.now}); err != nil {
		t.Fatal(err)
	}
	a.now = a.now.Add(8 * 24 * time.Hour)
	if _, err := a.answerer().ExpireWaiting(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := a.runs.Progress(t.Context(), j.ReplyID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("kept after a week: %v", err)
	}
}
