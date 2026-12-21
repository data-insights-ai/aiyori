// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/feedback"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Every saved version is kept; a rating belongs to the version that
// answered; the results sum answers, failures, cost and ratings per
// version, and a rater is forgotten or erased.
func TestRatingsAndVersionsAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ctx := t.Context()
	settings, f := postgres.NewStore(pool), postgres.NewFeedback(pool)
	at := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	id := uuid.NewV7()
	saveTwoVersions(t, settings, f, id, at)
	channel, rater := uuid.NewV7(), uuid.NewV7()
	run := runs.Run{
		ID: uuid.NewV7(), AssistantID: id, ChannelID: channel, MessageID: uuid.NewV7(), RequestedBy: rater, Trigger: runs.TriggerMention,
		Payer: runs.PayerChannel, State: chat.AnswerWriting, StartedAt: at,
	}
	if _, err := settings.StartRun(ctx, run, 30); err != nil {
		t.Fatal(err)
	}
	end := at.Add(time.Second)
	run.State, run.FinishedAt, run.AssistantVersion, run.Usage = chat.AnswerDone, &end, 2, runs.Usage{CostUSD: 0.5}
	if err := settings.FinishRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	rated, err := f.RatedRun(ctx, run.ID)
	if err != nil || rated.Version != 2 || rated.ChannelID != channel || rated.State != chat.AnswerDone {
		t.Fatalf("rated run %+v, %v", rated, err)
	}
	r := feedback.Rating{ID: uuid.NewV7(), AnswerID: run.ID, AssistantID: id, RaterID: rater, Reason: feedback.ReasonWrong, RatedAt: at}
	if err := f.SaveRating(ctx, r, nil); err != nil {
		t.Fatal(err)
	}
	r.ID = uuid.NewV7() // rating again keeps the row
	if err := f.SaveRating(ctx, r, nil); err != nil {
		t.Fatal(err)
	}
	mine, err := f.RatingsOf(ctx, rater, []uuid.UUID{run.ID})
	if err != nil || len(mine) != 1 || mine[0].Reason != feedback.ReasonWrong || mine[0].Version != 2 {
		t.Fatalf("mine %+v, %v", mine, err)
	}
	results, err := f.VersionResults(ctx, id, 3, 10)
	if err != nil || len(results) != 2 || results[0].Version != 2 || results[0].Answers != 1 || results[0].CostUSD != 0.5 ||
		results[0].Unhelpful != 1 || results[0].Reasons[feedback.ReasonWrong] != 1 || results[1].Answers != 0 {
		t.Fatalf("results %+v, %v", results, err)
	}
	checkForgetAndErase(t, f, id, run.ID, rater, at)
}

// saveTwoVersions saves an assistant and changes its instructions once:
// both versions are kept.
func saveTwoVersions(t *testing.T, settings *postgres.Store, f *postgres.Feedback, id uuid.UUID, at time.Time) {
	t.Helper()
	ctx := t.Context()
	s := assistant.Settings{AssistantID: id, Provider: "anthropic", Model: "claude-sonnet-5-5", Instructions: "Be brief.", UpdatedAt: at, Version: 1}
	if err := settings.InsertSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
	s.Instructions = "Be kind."
	if err := settings.UpdateSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
	if v, err := f.Version(ctx, id, 1); err != nil || v.Instructions != "Be brief." {
		t.Fatalf("version 1 %+v, %v", v, err)
	}
	if _, err := f.Version(ctx, id, 3); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("version 3: %v", err)
	}
}

// checkForgetAndErase forgets the rater of the answer's rating, which
// keeps counting, then erases the rater's ratings.
func checkForgetAndErase(t *testing.T, f *postgres.Feedback, id, answerID, rater uuid.UUID, at time.Time) {
	t.Helper()
	ctx := t.Context()
	if n, err := f.ForgetRatersBefore(ctx, at.Add(time.Hour), 10); err != nil || n != 1 {
		t.Errorf("forgot %d, %v", n, err)
	}
	if mine, _ := f.RatingsByRater(ctx, rater, uuid.Max(), 10); len(mine) != 0 {
		t.Errorf("a forgotten rater's %+v", mine)
	}
	if results, _ := f.VersionResults(ctx, id, 3, 10); results[0].Unhelpful != 1 {
		t.Errorf("a forgotten rating counts on: %+v", results[0])
	}
	if err := f.SaveRating(ctx, feedback.Rating{ID: uuid.NewV7(), AnswerID: answerID, RaterID: rater, Helpful: true, RatedAt: at}, nil); err != nil {
		t.Fatal(err)
	}
	if n, err := f.DeleteRatingsOf(ctx, rater); err != nil || n != 1 {
		t.Errorf("erased %d, %v", n, err)
	}
	if err := f.DeleteRating(ctx, answerID, rater, nil); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("delete none: %v", err)
	}
}

// A set's questions are snapshot into an evaluation with its sides; the
// work role stores the answers once and closes it, and the api reads the
// answers with their runs' cost.
func TestEvaluationsAgainstPostgreSQL(t *testing.T) {
	pool, name := testdb.New(t)
	ctx := t.Context()
	settings, f := postgres.NewStore(pool), postgres.NewFeedback(pool)
	workPool := testdb.Pool(t, name, "aiyori_work")
	work := postgres.NewFeedback(workPool)
	at := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	id := uuid.NewV7()
	err := settings.InsertSettings(ctx, assistant.Settings{AssistantID: id, Provider: "anthropic", Model: "claude-sonnet-5-5", UpdatedAt: at, Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	set := feedback.EvaluationSet{ID: uuid.NewV7(), AssistantID: id, Name: "Support", Questions: []string{"First?"}, CreatedAt: at, UpdatedAt: at}
	if err := f.InsertEvaluationSet(ctx, set, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	set.Questions = []string{"First?", "Second?"}
	if err := f.UpdateAgentEvaluationSet(ctx, set, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	if n, err := f.CountEvaluationSets(ctx, id); err != nil || n != 1 {
		t.Errorf("count %d, %v", n, err)
	}
	e := feedback.Evaluation{
		ID: uuid.NewV7(), AssistantID: id, SetID: set.ID, SetName: set.Name, Questions: set.Questions, State: feedback.StateRunning, CreatedAt: at,
		Sides: [2]feedback.Side{
			{Version: 1, Settings: feedback.Version{Provider: "anthropic", Model: "claude-sonnet-5-5"}},
			{Settings: feedback.Version{Provider: "anthropic", Model: "claude-haiku-5", Instructions: "Be kind."}},
		},
	}
	if err := f.InsertEvaluation(ctx, e, 1, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	run := evaluationRun(t, postgres.NewStore(workPool), id, at)
	a := feedback.Answer{Question: 1, Side: 1, Text: "Yes.", State: chat.AnswerDone}
	for range 2 {
		if err := work.SaveAnswer(ctx, e.ID, a, run, assistant.Event{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := work.FinishEvaluation(ctx, e.ID, feedback.StateDone, at, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	got, err := f.Evaluation(ctx, e.ID)
	if err != nil || got.State != feedback.StateDone || len(got.Answers) != 1 || got.Answers[0].CostUSD != 0.25 || got.Answers[0].InputTokens != 9 ||
		got.Sides[0].Version != 1 || got.Sides[1].Version != 0 || got.Sides[1].Settings.Instructions != "Be kind." {
		t.Fatalf("evaluation %+v, %v", got, err)
	}
	if err := f.DeleteAgentEvaluationSet(ctx, set.ID, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	list, err := f.Evaluations(ctx, id, uuid.Max(), 10)
	if err != nil || len(list) != 1 || list[0].SetID != (uuid.UUID{}) || list[0].Sides[1].Settings.Model != "claude-haiku-5" {
		t.Fatalf("list %+v, %v", list, err)
	}
	if err := f.DeleteAgentEvaluation(ctx, e.ID, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Evaluation(ctx, e.ID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("deleted: %v", err)
	}
}

// evaluationRun is a finished run of an evaluation, paid by the
// organization, as the work role records it.
func evaluationRun(t *testing.T, recorder *postgres.Store, id uuid.UUID, at time.Time) uuid.UUID {
	t.Helper()
	run := runs.Run{
		ID: uuid.NewV7(), AssistantID: id, RequestedBy: id, Trigger: runs.TriggerEvaluation, Payer: runs.PayerOrganization,
		State: chat.AnswerWriting, StartedAt: at,
	}
	if _, err := recorder.StartRun(t.Context(), run, 1); err != nil {
		t.Fatal(err)
	}
	run.State, run.Usage = chat.AnswerDone, runs.Usage{InputTokens: 9, CostUSD: 0.25}
	if err := recorder.FinishRun(t.Context(), run); err != nil {
		t.Fatal(err)
	}
	return run.ID
}

// One evaluation of an assistant runs at a time, and a person starts only
// so many an hour, deleted evaluations included; an
// evaluation's runs have no channel, stay out of the hourly run limit and
// sum as one row of usage; a run left writing is found; finished
// evaluations expire, and erasure keeps only the current version.
func TestEvaluationLifecycleAgainstPostgreSQL(t *testing.T) {
	pool, name := testdb.New(t)
	ctx := t.Context()
	settings, f := postgres.NewStore(pool), postgres.NewFeedback(pool)
	at := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	id := uuid.NewV7()
	saveTwoVersions(t, settings, f, id, at)
	set := feedback.EvaluationSet{ID: uuid.NewV7(), AssistantID: id, Name: "Support", Questions: []string{"First?"}, CreatedAt: at, UpdatedAt: at}
	if err := f.InsertEvaluationSet(ctx, set, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	e := feedback.Evaluation{
		ID: uuid.NewV7(), AssistantID: id, SetID: set.ID, SetName: set.Name, Questions: set.Questions, State: feedback.StateRunning,
		StartedBy: uuid.NewV7(), CreatedAt: at,
		Sides: [2]feedback.Side{
			{Version: 1, Settings: feedback.Version{Provider: "anthropic", Model: "claude-sonnet-5-5"}},
			{Settings: feedback.Version{Provider: "anthropic", Model: "claude-haiku-5"}},
		},
	}
	if err := f.InsertEvaluation(ctx, e, 2, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	second := e
	second.ID = uuid.NewV7()
	if err := f.InsertEvaluation(ctx, second, 2, assistant.Event{}); !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("a second running: %v", err)
	}
	if err := f.InsertEvaluation(ctx, second, 1, assistant.Event{}); !errors.Is(err, assistant.ErrRateLimited) {
		t.Errorf("past the hourly limit: %v", err)
	}
	checkRunLimit(t, settings, id, at)
	checkEvaluationUsage(t, pool, at)
	if open, err := settings.OpenEvaluationRuns(ctx, at.Add(time.Hour)); err != nil || len(open) != 0 {
		t.Errorf("open %v, %v", open, err)
	}
	// The work role finishes an evaluation, as the evaluator does.
	work := postgres.NewFeedback(testdb.Pool(t, name, "aiyori_work"))
	if err := work.FinishEvaluation(ctx, e.ID, feedback.StateDone, at, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	if n, err := f.ExpireEvaluations(ctx, at.Add(time.Second), 10); err != nil || n != 1 {
		t.Errorf("expired %d, %v", n, err)
	}
	checkEvaluationStarts(t, f, work, e)
	if err := f.DeleteAssistantFeedback(ctx, []uuid.UUID{id}); err != nil {
		t.Fatal(err)
	}
	if versions, _ := f.VersionsOf(ctx, []uuid.UUID{id}); len(versions) != 1 || versions[0].Version != 2 {
		t.Errorf("versions after the erasure %+v", versions)
	}
	if sets, _ := f.EvaluationSetsOf(ctx, []uuid.UUID{id}); len(sets) != 0 {
		t.Errorf("sets after the erasure %+v", sets)
	}
}

// checkRunLimit: an evaluation's run leaves the hourly run limit of its
// requester untouched.
func checkRunLimit(t *testing.T, recorder *postgres.Store, id uuid.UUID, at time.Time) {
	t.Helper()
	evaluationRun(t, recorder, id, at)
	direct := runs.Run{ID: uuid.NewV7(), AssistantID: id, ChannelID: uuid.NewV7(), MessageID: uuid.NewV7(), RequestedBy: id,
		Trigger: runs.TriggerDirect, Payer: runs.PayerPersonal, State: chat.AnswerWriting, StartedAt: at}
	if started, err := recorder.StartRun(t.Context(), direct, 1); err != nil || !started {
		t.Errorf("a run after an evaluation's: %v, %v", started, err)
	}
}

// checkEvaluationUsage sums the evaluation's run as the row evaluations.
func checkEvaluationUsage(t *testing.T, pool *pgxbackend.Pool, at time.Time) {
	t.Helper()
	rows, err := postgres.NewBilling(pool).Usage(t.Context(), billing.UsageQuery{From: at.Add(-time.Hour), To: at.Add(time.Hour), By: billing.ByChannel})
	i := slices.IndexFunc(rows, func(r billing.UsageRow) bool { return r.Group == "evaluations" })
	if err != nil || i < 0 || rows[i].Runs != 1 {
		t.Errorf("usage %+v, %v", rows, err)
	}
}

// checkEvaluationStarts: the start of e, which is deleted, still counts
// for its starter and for nobody else; an hour later it counts no more,
// the retention sweep deletes it, and erasure deletes the starter's
// starts.
func checkEvaluationStarts(t *testing.T, f, work *postgres.Feedback, e feedback.Evaluation) {
	t.Helper()
	ctx := t.Context()
	next := e
	next.ID, next.CreatedAt = uuid.NewV7(), e.CreatedAt.Add(30*time.Minute)
	if err := f.InsertEvaluation(ctx, next, 1, assistant.Event{}); !errors.Is(err, assistant.ErrRateLimited) {
		t.Errorf("after deleting the evaluation: %v", err)
	}
	other := next
	other.StartedBy = uuid.NewV7()
	startAndDelete(t, f, work, other)
	if starts, err := f.EvaluationStartsOf(ctx, e.StartedBy); err != nil || len(starts) != 1 || !starts[0].Equal(e.CreatedAt) {
		t.Errorf("starts %v, %v", starts, err)
	}
	next.CreatedAt = e.CreatedAt.Add(feedback.LimitWindow)
	startAndDelete(t, f, work, next)
	if n, err := f.ExpireEvaluationStarts(ctx, other.CreatedAt); err != nil || n != 2 {
		t.Errorf("expired %d starts, %v", n, err)
	}
	if err := f.DeleteEvaluationStartsOf(ctx, e.StartedBy); err != nil {
		t.Fatal(err)
	}
	if starts, err := f.EvaluationStartsOf(ctx, e.StartedBy); err != nil || len(starts) != 0 {
		t.Errorf("starts after the erasure %v, %v", starts, err)
	}
}

// startAndDelete starts e within a limit of one an hour, finishes it as
// the work role does and deletes it.
func startAndDelete(t *testing.T, f, work *postgres.Feedback, e feedback.Evaluation) {
	t.Helper()
	if err := f.InsertEvaluation(t.Context(), e, 1, assistant.Event{}); err != nil {
		t.Fatalf("start by %v at %v: %v", e.StartedBy, e.CreatedAt, err)
	}
	if err := work.FinishEvaluation(t.Context(), e.ID, feedback.StateDone, e.CreatedAt, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	if err := f.DeleteAgentEvaluation(t.Context(), e.ID, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
}
