// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package feedback_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/feedback"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

func TestTheOwnerKeepsEvaluationSets(t *testing.T) {
	f := newFixture(t)
	set, err := f.service.CreateAgentEvaluationSet(f.as(f.ada), f.helper, feedback.NewEvaluationSet{
		Name: " Support ", Questions: []string{" How do I reset my password? "},
	})
	if err != nil {
		t.Fatal(err)
	}
	if set.Name != "Support" || set.Questions[0] != "How do I reset my password?" {
		t.Errorf("set %+v", set)
	}
	bad := []feedback.NewEvaluationSet{
		{Name: "", Questions: []string{"q"}},
		{Name: "No questions"},
		{Name: "Blank", Questions: []string{"  "}},
		{Name: "Too many", Questions: make([]string, 21)},
		{Name: "Too long", Questions: []string{strings.Repeat("x", 4001)}},
	}
	for _, in := range bad {
		if _, err := f.service.CreateAgentEvaluationSet(f.as(f.ada), f.helper, in); !errors.Is(err, assistant.ErrInvalidInput) {
			t.Errorf("%q: %v", in.Name, err)
		}
	}
	_, err = f.service.CreateAgentEvaluationSet(f.as(f.bob), f.helper, feedback.NewEvaluationSet{Name: "x", Questions: []string{"q"}})
	if !errors.Is(err, assistant.ErrForbidden) {
		t.Errorf("a reader: %v", err)
	}
	_, err = f.service.UpdateAgentEvaluationSet(f.as(f.admin), f.org, set.ID, feedback.NewEvaluationSet{Name: "x", Questions: []string{"q"}})
	if !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("another assistant's set: %v", err)
	}
	set, err = f.service.UpdateAgentEvaluationSet(f.as(f.ada), f.helper, set.ID, feedback.NewEvaluationSet{Name: "Billing", Questions: []string{"a", "b"}})
	if err != nil || set.Name != "Billing" || len(set.Questions) != 2 {
		t.Fatalf("updated %+v, %v", set, err)
	}
	if sets, _ := f.service.EvaluationSets(f.as(f.ada), f.helper); len(sets) != 1 {
		t.Errorf("sets %+v", sets)
	}
	if err := f.service.DeleteAgentEvaluationSet(f.as(f.ada), f.helper, set.ID); err != nil {
		t.Fatal(err)
	}
	if evs := f.data.Events(); len(evs) != 3 || evs[0].Type != assistant.EvaluationSetUpdated || evs[0].Topics[0] != chat.UserTopic(f.ada) {
		t.Errorf("events %+v", evs)
	}
}

// startAgentEvaluation starts helper's version 1 against a candidate on a set
// of two questions.
func startAgentEvaluation(t *testing.T, f *fixture, assistantID uuid.UUID, ctx context.Context) feedback.Evaluation {
	t.Helper()
	set, err := f.service.CreateAgentEvaluationSet(ctx, assistantID, feedback.NewEvaluationSet{Name: "Support", Questions: []string{"First?", "Second?"}})
	if err != nil {
		t.Fatal(err)
	}
	e, err := f.service.StartAgentEvaluation(ctx, assistantID, feedback.NewEvaluation{SetID: set.ID, Sides: [2]feedback.SideChoice{
		{Version: 1},
		{Candidate: &feedback.Version{Provider: "anthropic", Model: "claude-haiku-5", Instructions: "Be kind."}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestAnEvaluationComparesASavedVersionWithACandidate(t *testing.T) {
	f := newFixture(t)
	e := startAgentEvaluation(t, f, f.helper, f.as(f.ada))
	if e.State != feedback.StateRunning || e.Sides[0].Version != 1 || e.Sides[0].Settings.Instructions != "Be brief." ||
		e.Sides[1].Version != 0 || e.Sides[1].Settings.Model != "claude-haiku-5" || len(e.Questions) != 2 {
		t.Errorf("evaluation %+v", e)
	}
	if q := f.queue.Enqueued(); len(q) != 1 || q[0] != e.ID {
		t.Errorf("enqueued %v", q)
	}
	if len(f.audit.entries) != 1 || f.audit.entries[0].Action != audit.AssistantEvaluated || f.audit.entries[0].Details["versions"] != "1,0" {
		t.Errorf("audit %+v", f.audit.entries)
	}
	if err := f.service.DeleteAgentEvaluation(f.as(f.ada), f.helper, e.ID); !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("deleting a running one: %v", err)
	}
	sets, _ := f.service.EvaluationSets(f.as(f.ada), f.helper)
	bad := [][2]feedback.SideChoice{
		{{Version: 7}, {Version: 1}},
		{{}, {Version: 1}},
		{{Version: 1, Candidate: &feedback.Version{Provider: "anthropic", Model: "claude-haiku-5"}}, {Version: 1}},
		{{Candidate: &feedback.Version{Provider: "anthropic", Model: "none"}}, {Version: 1}},
	}
	for _, sides := range bad {
		_, err := f.service.StartAgentEvaluation(f.as(f.ada), f.helper, feedback.NewEvaluation{SetID: sets[0].ID, Sides: sides})
		if !errors.Is(err, assistant.ErrInvalidInput) {
			t.Errorf("%+v: %v", sides, err)
		}
	}
	f.queue.Err = errors.New("queue down")
	sameTwice := feedback.NewEvaluation{SetID: sets[0].ID, Sides: [2]feedback.SideChoice{{Version: 1}, {Version: 1}}}
	_, err := f.service.StartAgentEvaluation(f.as(f.ada), f.helper, sameTwice)
	if err == nil {
		t.Error("started without a queue")
	}
	if page, _ := f.service.Evaluations(f.as(f.ada), f.helper, "", 0); len(page.Items) != 1 {
		t.Errorf("one that nothing answers stays: %+v", page.Items)
	}
}

// bills is billing for the evaluator: it charges every bill, or refuses
// with refuse, and keeps the bills and the settled costs.
type bills struct {
	got     []runs.Bill
	settled float64
	refuse  chat.AnswerProblem
}

func (b *bills) Charge(_ context.Context, bill runs.Bill) (runs.Charge, chat.AnswerProblem, error) {
	b.got = append(b.got, bill)
	payer := runs.PayerPersonal
	if bill.Organization {
		payer = runs.PayerOrganization
	}
	if b.refuse != "" {
		return runs.Charge{Payer: payer}, b.refuse, nil
	}
	return runs.Charge{Payer: payer, KeyID: uuid.NewV7(), KeyScope: runs.ScopePerson, Secret: "sk-test"}, "", nil
}

func (b *bills) Settle(_ context.Context, _ runs.Charge, cost float64) { b.settled += cost }

func (b *bills) KeyedProviders(context.Context) (map[string]bool, error) { return nil, nil }

func newEvaluator(f *fixture, b *bills, w *assistanttest.Writer) *feedback.Evaluator {
	return evaluatorWithin(f, b, w, runs.DefaultLimits)
}

func evaluatorWithin(f *fixture, b *bills, w *assistanttest.Writer, limits runs.Limits) *feedback.Evaluator {
	return feedback.NewEvaluator(feedback.EvaluatorPorts{
		Store: f.data, Open: f.runs, People: f.people, Runs: f.runs, Billing: b, Writer: w, Models: assistanttest.TestModels,
		Instructions: assistanttest.NewStore(),
		Now:          func() time.Time { return f.now },
	}, limits)
}

func TestTheWorkRoleAnswersEachQuestionOnBothSidesPaidByTheOwner(t *testing.T) {
	f := newFixture(t)
	e := startAgentEvaluation(t, f, f.helper, f.as(f.ada))
	b := &bills{}
	w := &assistanttest.Writer{Pieces: []string{"An ", "answer."}, Usage: runs.Usage{Model: "claude-sonnet-5-5", InputTokens: 10, CostUSD: 0.5}}
	if err := newEvaluator(f, b, w).Evaluate(t.Context(), e.ID); err != nil {
		t.Fatal(err)
	}
	got, err := f.service.Evaluation(f.as(f.ada), f.helper, e.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != feedback.StateDone || len(got.Answers) != 4 || got.Answers[0].Text != "An answer." || got.Cost() != [2]float64{1, 1} {
		t.Errorf("evaluation %+v", got)
	}
	calls := w.Calls()
	if len(calls) != 4 || calls[0].Secret != "sk-test" || len(calls[0].Tools) != 0 ||
		calls[1].Model != "claude-haiku-5" || !strings.Contains(calls[1].System, "Be kind.") {
		t.Errorf("calls %+v", calls)
	}
	if !strings.Contains(calls[0].Messages[0].Text, "First?") {
		t.Errorf("the question as data: %q", calls[0].Messages[0].Text)
	}
	checkPaidByOwner(t, f, b)
	// Evaluation runs are no answers of a version.
	if page, _ := f.service.Versions(f.as(f.ada), f.helper, "", 0); page.Items[0].Answers != 0 {
		t.Errorf("results %+v", page.Items)
	}
	// A job that runs again leaves it as it is.
	if err := newEvaluator(f, b, w).Evaluate(t.Context(), e.ID); err != nil || len(w.Calls()) != 4 {
		t.Errorf("again: %v, %d calls", err, len(w.Calls()))
	}
	if err := f.service.DeleteAgentEvaluation(f.as(f.ada), f.helper, e.ID); err != nil {
		t.Errorf("delete: %v", err)
	}
}

func TestTheOrganizationPaysForItsAssistantsEvaluation(t *testing.T) {
	f := newFixture(t)
	e := startAgentEvaluation(t, f, f.org, f.as(f.admin))
	b := &bills{refuse: chat.ProblemNoOrganizationKey}
	w := &assistanttest.Writer{Pieces: []string{"never"}}
	if err := newEvaluator(f, b, w).Evaluate(t.Context(), e.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := f.data.Evaluation(t.Context(), e.ID)
	if got.State != feedback.StateDone || len(got.Answers) != 4 || got.Answers[0].Problem != chat.ProblemNoOrganizationKey || len(w.Calls()) != 0 {
		t.Errorf("evaluation %+v", got)
	}
	if !b.got[0].Organization || b.got[0].PersonID != f.org {
		t.Errorf("bill %+v", b.got[0])
	}
	if evs := f.data.Events(); evs[len(evs)-1].Topics[0] != "user:"+f.admin.String() {
		t.Errorf("told %+v", evs[len(evs)-1])
	}
}

func TestAnEvaluationWhoseJobGivesUpFails(t *testing.T) {
	f := newFixture(t)
	e := startAgentEvaluation(t, f, f.helper, f.as(f.ada))
	ev := newEvaluator(f, &bills{}, &assistanttest.Writer{Err: assistant.ErrUnavailable})
	if err := ev.Evaluate(t.Context(), e.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := f.data.Evaluation(t.Context(), e.ID)
	if got.Answers[0].State != chat.AnswerFailed || got.Answers[0].Problem != chat.ProblemUnavailable {
		t.Errorf("answers %+v", got.Answers)
	}
	second := startAgentEvaluation(t, f, f.helper, f.as(f.ada))
	if err := ev.Abandon(t.Context(), second.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.data.Evaluation(t.Context(), second.ID); got.State != feedback.StateFailed {
		t.Errorf("abandoned %+v", got)
	}
	if err := ev.Evaluate(t.Context(), uuid.NewV7()); err != nil {
		t.Errorf("a deleted one: %v", err)
	}
}

// checkPaidByOwner checks that ada, helper's owner, was billed for every
// answer and that each is her run on the personal side.
func checkPaidByOwner(t *testing.T, f *fixture, b *bills) {
	t.Helper()
	for _, bill := range b.got {
		if bill.Trigger != runs.TriggerEvaluation || bill.PersonID != f.ada || bill.Organization {
			t.Errorf("bill %+v", bill)
		}
	}
	if b.settled != 2 {
		t.Errorf("settled %v", b.settled)
	}
	for _, r := range f.runs.All() {
		if r.Trigger == runs.TriggerEvaluation && (r.RequestedBy != f.ada || r.Payer != runs.PayerPersonal || r.State != chat.AnswerDone) {
			t.Errorf("run %+v", r)
		}
	}
}
