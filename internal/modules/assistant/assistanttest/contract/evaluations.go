// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/feedback"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// evaluationsCases are what the feedback's store holds of the evaluation
// sets and the evaluations run on them.
var evaluationsCases = cases{
	{"a set is stored, listed by name, changed and deleted", evaluationSets},
	{"one evaluation of an assistant runs at a time, within a person's rate", startedEvaluations},
	{"an evaluation keeps one answer per question and side with its run's usage", evaluationAnswers},
	{"an evaluation is finished once, listed newest first and deleted", finishedEvaluations},
	{"a person's starts and the old evaluations expire", expiredEvaluations},
}

// evaluationSet stores a set of bot's named name at minute.
func evaluationSet(t *testing.T, s Stores, bot uuid.UUID, name string, minute int) feedback.EvaluationSet {
	t.Helper()
	set := feedback.EvaluationSet{
		ID: uuid.NewV7(), AssistantID: bot, Name: name, Questions: []string{"Who?", "Why?"}, CreatedAt: at(minute), UpdatedAt: at(minute),
	}
	if err := s.Feedback.InsertEvaluationSet(t.Context(), set, assistant.Event{Type: assistant.EvaluationSetUpdated}); err != nil {
		t.Fatal(err)
	}
	return set
}

// evaluation is an evaluation of set by ada at minute, both sides on
// version 1.
func evaluation(set feedback.EvaluationSet, ada uuid.UUID, minute int) feedback.Evaluation {
	side := feedback.Side{Version: 1, Settings: feedback.Version{Provider: "anthropic", Model: "claude", Instructions: "Be brief."}}
	other := side
	other.Settings.Model = "sonnet"
	return feedback.Evaluation{ID: uuid.NewV7(), AssistantID: set.AssistantID, SetID: set.ID, SetName: set.Name, Questions: set.Questions,
		Sides: [2]feedback.Side{side, other}, State: feedback.StateRunning, StartedBy: ada, CreatedAt: at(minute)}
}

var evaluationEvent = assistant.Event{Type: assistant.EvaluationUpdated}

// evaluate starts e, failing the test unless it started.
func evaluate(t *testing.T, s Stores, e feedback.Evaluation) feedback.Evaluation {
	t.Helper()
	if err := s.Feedback.InsertEvaluation(t.Context(), e, 10, evaluationEvent); err != nil {
		t.Fatal(err)
	}
	return e
}

func evaluationIDs(list []feedback.Evaluation) []uuid.UUID {
	out := make([]uuid.UUID, len(list))
	for i, e := range list {
		out[i] = e.ID
	}
	return out
}

func evaluationSets(t *testing.T, s Stores) {
	ctx, bot := t.Context(), settings(t, s, 1).AssistantID
	beta, alpha := evaluationSet(t, s, bot, "beta", 1), evaluationSet(t, s, bot, "alpha", 2)
	evaluationSet(t, s, settings(t, s, 1).AssistantID, "other", 1)
	sets := must(s.Feedback.EvaluationSets(ctx, bot))(t)
	if len(sets) != 2 || sets[0].ID != alpha.ID || sets[1].ID != beta.ID || !slices.Equal(sets[0].Questions, alpha.Questions) {
		t.Errorf("bot's, by name: %+v", sets)
	}
	if n := must(s.Feedback.CountEvaluationSets(ctx, bot))(t); n != 2 {
		t.Errorf("counted: %d", n)
	}
	changed := beta
	changed.Name, changed.Questions, changed.UpdatedAt = "gamma", []string{"What?"}, at(5)
	if err := s.Feedback.UpdateAgentEvaluationSet(ctx, changed, evaluationEvent); err != nil {
		t.Fatal(err)
	}
	got := must(s.Feedback.EvaluationSet(ctx, beta.ID))(t)
	if got.Name != "gamma" || !slices.Equal(got.Questions, []string{"What?"}) || got.AssistantID != bot ||
		!got.UpdatedAt.Equal(at(5)) || !got.CreatedAt.Equal(at(1)) {
		t.Errorf("changed: %+v", got)
	}
	running := evaluate(t, s, evaluation(got, uuid.NewV7(), 6))
	if err := s.Feedback.DeleteAgentEvaluationSet(ctx, beta.ID, evaluationEvent); err != nil {
		t.Fatal(err)
	}
	if e := must(s.Feedback.Evaluation(ctx, running.ID))(t); e.SetID != (uuid.UUID{}) || e.SetName != "gamma" || len(e.Questions) != 1 {
		t.Errorf("an evaluation keeps its questions without the set: %+v", e)
	}
	unknown := changed
	unknown.ID = uuid.NewV7()
	for name, err := range map[string]error{
		"read":    second(s.Feedback.EvaluationSet(ctx, beta.ID)),
		"changed": s.Feedback.UpdateAgentEvaluationSet(ctx, unknown, evaluationEvent),
		"deleted": s.Feedback.DeleteAgentEvaluationSet(ctx, beta.ID, evaluationEvent),
	} {
		if !errors.Is(err, assistant.ErrNotFound) {
			t.Errorf("a gone set %s: %v", name, err)
		}
	}
}

func startedEvaluations(t *testing.T, s Stores) {
	ctx, ada := t.Context(), uuid.NewV7()
	set := evaluationSet(t, s, settings(t, s, 1).AssistantID, "set", 1)
	first := evaluate(t, s, evaluation(set, ada, 2))
	got := must(s.Feedback.Evaluation(ctx, first.ID))(t)
	if got.AssistantID != set.AssistantID || got.SetID != set.ID || got.SetName != "set" || !slices.Equal(got.Questions, set.Questions) ||
		got.State != feedback.StateRunning || got.Sides != first.Sides || !got.CreatedAt.Equal(at(2)) || got.FinishedAt != nil || len(got.Answers) != 0 {
		t.Errorf("started: %+v", got)
	}
	if err := s.Feedback.InsertEvaluation(ctx, evaluation(set, uuid.NewV7(), 3), 10, evaluationEvent); !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("a second running evaluation of the assistant: %v", err)
	}
	other := evaluationSet(t, s, settings(t, s, 1).AssistantID, "other", 1)
	if err := s.Feedback.InsertEvaluation(ctx, evaluation(other, ada, 3), 1, evaluationEvent); !errors.Is(err, assistant.ErrRateLimited) {
		t.Errorf("ada's second start within the hour at one an hour: %v", err)
	}
	if err := s.Feedback.DeleteAgentEvaluation(ctx, first.ID, evaluationEvent); err != nil {
		t.Fatal(err)
	}
	if err := s.Feedback.InsertEvaluation(ctx, evaluation(other, ada, 61), 1, evaluationEvent); !errors.Is(err, assistant.ErrRateLimited) {
		t.Errorf("a deleted evaluation's start still counts: %v", err)
	}
	evaluate(t, s, evaluation(other, ada, 63))
	if got := must(s.Feedback.EvaluationStartsOf(ctx, ada))(t); len(got) != 2 || !got[0].Equal(at(2)) || !got[1].Equal(at(63)) {
		t.Errorf("ada's starts, oldest first: %v", got)
	}
}

func evaluationAnswers(t *testing.T, s Stores) {
	ctx, ada := t.Context(), uuid.NewV7()
	set := evaluationSet(t, s, settings(t, s, 1).AssistantID, "set", 1)
	e := evaluate(t, s, evaluation(set, ada, 2))
	answerRun := func(cost float64) uuid.UUID {
		r := start(t, s, run(ada, set.AssistantID, runs.TriggerEvaluation, 3))
		done := at(4)
		r.State, r.FinishedAt, r.Usage = chat.AnswerDone, &done, runs.Usage{InputTokens: 7, OutputTokens: 3, CostUSD: cost}
		if err := s.Runs.FinishRun(ctx, r); err != nil {
			t.Fatal(err)
		}
		return r.ID
	}
	for _, a := range []feedback.Answer{
		{Question: 1, Side: 0, Text: "Because.", State: chat.AnswerDone},
		{Question: 0, Side: 1, Text: "", State: chat.AnswerFailed, Problem: chat.ProblemDisabled},
		{Question: 0, Side: 0, Text: "Ada.", State: chat.AnswerDone},
	} {
		if err := s.Feedback.SaveAnswer(ctx, e.ID, a, answerRun(0.5), evaluationEvent); err != nil {
			t.Fatal(err)
		}
	}
	err := s.Feedback.SaveAnswer(ctx, e.ID, feedback.Answer{Question: 0, Side: 0, Text: "Again.", State: chat.AnswerDone}, answerRun(1), evaluationEvent)
	if err != nil {
		t.Fatal(err)
	}
	got := must(s.Feedback.Evaluation(ctx, e.ID))(t).Answers
	if len(got) != 3 || got[0].Question != 0 || got[0].Side != 0 || got[0].Text != "Ada." ||
		got[0].InputTokens != 7 || got[0].OutputTokens != 3 || got[0].CostUSD != 0.5 ||
		got[1].Side != 1 || got[1].State != chat.AnswerFailed || got[1].Problem != chat.ProblemDisabled || got[2].Question != 1 {
		t.Errorf("by question and side, the first answer kept: %+v", got)
	}
	if got := must(s.Feedback.Evaluations(ctx, set.AssistantID, uuid.Max(), 10))(t); len(got) != 1 || len(got[0].Answers) != 0 || got[0].Sides != e.Sides {
		t.Errorf("listed with sides, without answers: %+v", got)
	}
	if got := must(s.Feedback.EvaluationsOf(ctx, []uuid.UUID{set.AssistantID}))(t); len(got) != 1 || len(got[0].Answers) != 3 {
		t.Errorf("an assistant's for its owner, with answers: %+v", got)
	}
}

func finishedEvaluations(t *testing.T, s Stores) {
	ctx, ada := t.Context(), uuid.NewV7()
	set := evaluationSet(t, s, settings(t, s, 1).AssistantID, "set", 1)
	first := evaluate(t, s, evaluation(set, ada, 2))
	for _, state := range []feedback.State{feedback.StateDone, feedback.StateFailed} {
		if err := s.Feedback.FinishEvaluation(ctx, first.ID, state, at(3), evaluationEvent); err != nil {
			t.Fatal(err)
		}
	}
	got := must(s.Feedback.Evaluation(ctx, first.ID))(t)
	if got.State != feedback.StateDone || got.FinishedAt == nil || !got.FinishedAt.Equal(at(3)) {
		t.Errorf("finished once: %+v", got)
	}
	if err := s.Feedback.FinishEvaluation(ctx, uuid.NewV7(), feedback.StateDone, at(3), evaluationEvent); err != nil {
		t.Errorf("an unknown evaluation finished: %v", err)
	}
	second := evaluate(t, s, evaluation(set, ada, 4))
	if got := evaluationIDs(must(s.Feedback.Evaluations(ctx, set.AssistantID, uuid.Max(), 10))(t)); !equalIDs(got, second.ID, first.ID) {
		t.Errorf("newest first: %v", got)
	}
	if got := evaluationIDs(must(s.Feedback.Evaluations(ctx, set.AssistantID, second.ID, 10))(t)); !equalIDs(got, first.ID) {
		t.Errorf("older than the second: %v", got)
	}
	if err := s.Feedback.DeleteAgentEvaluation(ctx, first.ID, evaluationEvent); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Feedback.Evaluation(ctx, first.ID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("deleted: %v", err)
	}
	if err := s.Feedback.DeleteAgentEvaluation(ctx, first.ID, evaluationEvent); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("deleted again: %v", err)
	}
	if err := s.Feedback.DeleteAssistantFeedback(ctx, []uuid.UUID{set.AssistantID}); err != nil {
		t.Fatal(err)
	}
	if got := must(s.Feedback.EvaluationSetsOf(ctx, []uuid.UUID{set.AssistantID}))(t); len(got) != 0 {
		t.Errorf("the assistant's sets after its feedback went: %+v", got)
	}
	if got := must(s.Feedback.EvaluationsOf(ctx, []uuid.UUID{set.AssistantID}))(t); len(got) != 0 {
		t.Errorf("its evaluations: %+v", got)
	}
}

func expiredEvaluations(t *testing.T, s Stores) {
	ctx, ada, bob := t.Context(), uuid.NewV7(), uuid.NewV7()
	var done []feedback.Evaluation
	for minute := 1; minute <= 3; minute++ {
		set := evaluationSet(t, s, settings(t, s, 1).AssistantID, "set", 1)
		e := evaluate(t, s, evaluation(set, []uuid.UUID{ada, bob, ada}[minute-1], minute))
		if minute < 3 {
			if err := s.Feedback.FinishEvaluation(ctx, e.ID, feedback.StateDone, at(minute+10), evaluationEvent); err != nil {
				t.Fatal(err)
			}
		}
		done = append(done, e)
	}
	if n := must(s.Feedback.ExpireEvaluations(ctx, at(12), 10))(t); n != 1 {
		t.Errorf("finished before minute 12: %d", n)
	}
	if _, err := s.Feedback.Evaluation(ctx, done[0].ID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("the expired one: %v", err)
	}
	if n := must(s.Feedback.ExpireEvaluations(ctx, at(59), 10))(t); n != 1 {
		t.Errorf("the other finished one, the running stays: %d", n)
	}
	if n := must(s.Feedback.ExpireEvaluationStarts(ctx, at(2)))(t); n != 2 {
		t.Errorf("the starts at or before minute 2: %d", n)
	}
	if got := must(s.Feedback.EvaluationStartsOf(ctx, ada))(t); len(got) != 1 || !got[0].Equal(at(3)) {
		t.Errorf("ada's left: %v", got)
	}
	if err := s.Feedback.DeleteEvaluationStartsOf(ctx, ada); err != nil {
		t.Fatal(err)
	}
	if got := must(s.Feedback.EvaluationStartsOf(ctx, ada))(t); len(got) != 0 {
		t.Errorf("ada's deleted: %v", got)
	}
}
