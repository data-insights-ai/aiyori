// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package feedback_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/feedback"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

func TestOneEvaluationOfAnAssistantRunsAtATime(t *testing.T) {
	f := newFixture(t)
	e := startAgentEvaluation(t, f, f.helper, f.as(f.ada))
	in := feedback.NewEvaluation{SetID: e.SetID, Sides: [2]feedback.SideChoice{{Version: 1}, {Version: 1}}}
	if _, err := f.service.StartAgentEvaluation(f.as(f.ada), f.helper, in); !errors.Is(err, assistant.ErrConflict) {
		t.Fatalf("a second while one runs: %v", err)
	}
	if len(f.queue.Enqueued()) != 1 {
		t.Errorf("enqueued %v", f.queue.Enqueued())
	}
	// Another assistant's runs beside it.
	startAgentEvaluation(t, f, f.org, f.as(f.admin))
	if err := newEvaluator(f, &bills{}, &assistanttest.Writer{Pieces: []string{"Yes."}}).Evaluate(t.Context(), e.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.StartAgentEvaluation(f.as(f.ada), f.helper, in); err != nil {
		t.Errorf("once the first is done: %v", err)
	}
}

// An evaluation's answers all run whatever the hourly run limit: the
// evaluations are limited as a whole.
func TestEvaluationRunsStayOutOfTheHourlyRunLimit(t *testing.T) {
	f := newFixture(t)
	e := startAgentEvaluation(t, f, f.helper, f.as(f.ada))
	limits := runs.DefaultLimits
	limits.PerPersonPerHour = 1
	w := &assistanttest.Writer{Pieces: []string{"Yes."}, Usage: runs.Usage{CostUSD: 0.1}}
	if err := evaluatorWithin(f, &bills{}, w, limits).Evaluate(t.Context(), e.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := f.data.Evaluation(t.Context(), e.ID)
	if len(w.Calls()) != 4 || len(got.Answers) != 4 || got.State != feedback.StateDone || len(f.runs.All()) != 4 {
		t.Fatalf("%d calls, %d runs, evaluation %+v", len(w.Calls()), len(f.runs.All()), got)
	}
	for _, a := range got.Answers {
		if a.State != chat.AnswerDone {
			t.Errorf("answer %+v", a)
		}
	}
}

// A person starts at most EvaluationsPerHour evaluations an hour, of any
// assistant, and deleting them gives no start back; another person's
// count is apart. The starts are the person's data: exported, erased and
// expired once they count no more.
func TestAPersonStartsOnlySoManyEvaluationsAnHour(t *testing.T) {
	f := newFixture(t)
	for range 2 {
		e := startAgentEvaluation(t, f, f.helper, f.as(f.ada))
		if err := newEvaluator(f, &bills{}, &assistanttest.Writer{Pieces: []string{"Yes."}}).Evaluate(t.Context(), e.ID); err != nil {
			t.Fatal(err)
		}
		if err := f.service.DeleteAgentEvaluation(f.as(f.ada), f.helper, e.ID); err != nil {
			t.Fatal(err)
		}
	}
	set, err := f.service.CreateAgentEvaluationSet(f.as(f.ada), f.helper, feedback.NewEvaluationSet{Name: "More", Questions: []string{"Third?"}})
	if err != nil {
		t.Fatal(err)
	}
	in := feedback.NewEvaluation{SetID: set.ID, Sides: [2]feedback.SideChoice{{Version: 1}, {Version: 1}}}
	if _, err := f.service.StartAgentEvaluation(f.as(f.ada), f.helper, in); !errors.Is(err, assistant.ErrRateLimited) {
		t.Fatalf("a third in the hour, the first two deleted: %v", err)
	}
	startAgentEvaluation(t, f, f.org, f.as(f.admin))
	records := feedback.NewRecords(f.data)
	if starts, err := records.StartsBy(t.Context(), f.ada); err != nil || len(starts) != 2 {
		t.Errorf("exported starts %v, %v", starts, err)
	}
	if n, err := records.ExpireStarts(t.Context(), f.now.Add(feedback.LimitWindow-time.Second)); err != nil || n != 0 {
		t.Errorf("expired %d within the hour, %v", n, err)
	}
	f.now = f.now.Add(feedback.LimitWindow)
	if _, err := f.service.StartAgentEvaluation(f.as(f.ada), f.helper, in); err != nil {
		t.Errorf("an hour later: %v", err)
	}
	if n, err := records.ExpireStarts(t.Context(), f.now); err != nil || n != 3 {
		t.Errorf("expired %d starts an hour old, %v", n, err)
	}
	if err := records.Erase(t.Context(), f.ada); err != nil {
		t.Fatal(err)
	}
	if starts, _ := records.StartsBy(t.Context(), f.ada); len(starts) != 0 {
		t.Errorf("starts after the erasure %v", starts)
	}
}

// doneRuns and doneAnswers fail once their context ended, as PostgreSQL
// does: what the evaluator writes after a call must not depend on the
// job's time.
type doneRuns struct{ *assistanttest.Runs }

func (r doneRuns) FinishRun(ctx context.Context, run runs.Run) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return r.Runs.FinishRun(ctx, run)
}

type doneAnswers struct{ *assistanttest.Feedback }

func (s doneAnswers) SaveAnswer(ctx context.Context, id uuid.UUID, a feedback.Answer, runID uuid.UUID, ev assistant.Event) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.Feedback.SaveAnswer(ctx, id, a, runID, ev)
}

// A call the job's end cut off (a stop of the work role, its time) is paid
// and recorded, and is no answer of its side: the job asks it again.
func TestAQuestionTheJobsEndCutOffIsAskedAgain(t *testing.T) {
	f := newFixture(t)
	e := startAgentEvaluation(t, f, f.helper, f.as(f.ada))
	ctx, cancel := context.WithCancel(t.Context())
	w := &assistanttest.Writer{Pieces: []string{"Half"}, Usage: runs.Usage{CostUSD: 0.4}, OnCall: func(runs.Call) error {
		cancel()
		return nil
	}}
	b := &bills{}
	ev := feedback.NewEvaluator(feedback.EvaluatorPorts{
		Store: doneAnswers{f.data}, Open: f.runs, People: f.people, Runs: doneRuns{f.runs}, Billing: b, Writer: w, Models: assistanttest.TestModels,
		Instructions: assistanttest.NewStore(),
		Now:          func() time.Time { return f.now },
	}, runs.DefaultLimits)
	if err := ev.Evaluate(ctx, e.ID); !errors.Is(err, runs.ErrInterrupted) {
		t.Fatalf("the stopped job: %v", err)
	}
	all := f.runs.All()
	if len(all) != 1 || all[0].State == chat.AnswerWriting || all[0].Usage.CostUSD != 0.4 || b.settled != 0.4 {
		t.Fatalf("runs %+v, settled %v", all, b.settled)
	}
	if got, _ := f.data.Evaluation(t.Context(), e.ID); len(got.Answers) != 0 || got.State != feedback.StateRunning {
		t.Errorf("%s with answers %+v", got.State, got.Answers)
	}
	w.OnCall = nil
	if err := ev.Evaluate(t.Context(), e.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := f.data.Evaluation(t.Context(), e.ID)
	if got.State != feedback.StateDone || len(got.Answers) != 2*len(got.Questions) || got.Answers[0].State != chat.AnswerDone {
		t.Errorf("the job again: %s with answers %+v", got.State, got.Answers)
	}
}

func TestEvaluationRunsLeftWritingFail(t *testing.T) {
	f := newFixture(t)
	start := func(at time.Time, trigger runs.Trigger) uuid.UUID {
		r := runs.Run{
			ID: uuid.NewV7(), AssistantID: f.helper, RequestedBy: f.ada, Trigger: trigger, Payer: runs.PayerPersonal,
			State: chat.AnswerWriting, StartedAt: at,
		}
		if _, err := f.runs.StartRun(t.Context(), r, 100); err != nil {
			t.Fatal(err)
		}
		return r.ID
	}
	lost := start(f.now.Add(-10*time.Minute), runs.TriggerEvaluation)
	running := start(f.now.Add(-time.Minute), runs.TriggerEvaluation)
	command := start(f.now.Add(-10*time.Minute), runs.TriggerCommand)
	n, err := newEvaluator(f, &bills{}, &assistanttest.Writer{}).CloseStale(t.Context())
	if err != nil || n != 1 {
		t.Fatalf("closed %d, %v", n, err)
	}
	if r, _ := f.runs.Recorded(lost); r.State != chat.AnswerFailed || r.Problem != chat.ProblemTimedOut || r.FinishedAt == nil {
		t.Errorf("the lost run %+v", r)
	}
	for _, id := range []uuid.UUID{running, command} {
		if r, _ := f.runs.Recorded(id); r.State != chat.AnswerWriting {
			t.Errorf("%s was closed: %+v", r.Trigger, r)
		}
	}
}

func TestAPersonsAssistantsKeepTheirWritingAsTheirs(t *testing.T) {
	f := newFixture(t)
	records := feedback.NewRecords(f.data)
	f.beKind(t)
	done := startAgentEvaluation(t, f, f.helper, f.as(f.ada))
	if err := newEvaluator(f, &bills{}, &assistanttest.Writer{Pieces: []string{"Yes."}}).Evaluate(t.Context(), done.ID); err != nil {
		t.Fatal(err)
	}
	data, err := records.AssistantsData(t.Context(), []uuid.UUID{f.helper})
	if err != nil || len(data.Versions) != 2 || len(data.Sets) != 1 || len(data.Evaluations) != 1 || len(data.Evaluations[0].Answers) != 4 {
		t.Fatalf("export %+v, %v", data, err)
	}
	if data.Versions[0].Instructions != "Be brief." || data.Evaluations[0].Sides[1].Settings.Instructions != "Be kind." {
		t.Errorf("export %+v", data)
	}
	// Retention takes only what finished before the cut.
	running := startAgentEvaluation(t, f, f.helper, f.as(f.ada))
	if n, err := records.ExpireBefore(t.Context(), time.Now().Add(time.Hour)); err != nil || n != 1 {
		t.Errorf("expired %d, %v", n, err)
	}
	if _, err := f.data.Evaluation(t.Context(), running.ID); err != nil {
		t.Errorf("a running one expired: %v", err)
	}
	if err := records.EraseAssistants(t.Context(), []uuid.UUID{f.helper}); err != nil {
		t.Fatal(err)
	}
	data, _ = records.AssistantsData(t.Context(), []uuid.UUID{f.helper})
	if len(data.Versions) != 1 || data.Versions[0].Version != 2 || len(data.Sets) != 0 || len(data.Evaluations) != 0 {
		t.Errorf("after the erasure %+v", data)
	}
}
