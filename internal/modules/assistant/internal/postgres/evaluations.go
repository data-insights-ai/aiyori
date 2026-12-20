// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/feedback"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres/gen"
)

// EvaluationSets implements feedback.Store.
func (f *Feedback) EvaluationSets(ctx context.Context, assistantID uuid.UUID) ([]feedback.EvaluationSet, error) {
	rows, err := f.q(ctx).EvaluationSets(ctx, assistantID)
	if err != nil {
		return nil, err
	}
	out := make([]feedback.EvaluationSet, len(rows))
	for i, r := range rows {
		out[i] = toSet(r)
	}
	return out, nil
}

// EvaluationSet implements feedback.Store.
func (f *Feedback) EvaluationSet(ctx context.Context, id uuid.UUID) (feedback.EvaluationSet, error) {
	row, err := f.q(ctx).EvaluationSet(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return feedback.EvaluationSet{}, assistant.ErrNotFound
	}
	return toSet(row), err
}

func toSet(r gen.AssistantEvaluationSet) feedback.EvaluationSet {
	return feedback.EvaluationSet{ID: r.ID, AssistantID: r.AssistantID, Name: r.Name, Questions: r.Questions, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

// CountEvaluationSets implements feedback.Store.
func (f *Feedback) CountEvaluationSets(ctx context.Context, assistantID uuid.UUID) (int, error) {
	n, err := f.q(ctx).CountEvaluationSets(ctx, assistantID)
	return int(n), err
}

// InsertEvaluationSet implements feedback.Store.
func (f *Feedback) InsertEvaluationSet(ctx context.Context, s feedback.EvaluationSet, ev assistant.Event) error {
	return f.changes.inTx(ctx, ev, func(q *gen.Queries) error {
		return q.InsertEvaluationSet(ctx, gen.InsertEvaluationSetParams{
			ID: s.ID, AssistantID: s.AssistantID, Name: s.Name, Questions: s.Questions, CreatedAt: s.CreatedAt,
		})
	})
}

// UpdateAgentEvaluationSet implements feedback.Store.
func (f *Feedback) UpdateAgentEvaluationSet(ctx context.Context, s feedback.EvaluationSet, ev assistant.Event) error {
	return f.changes.inTx(ctx, ev, func(q *gen.Queries) error {
		n, err := q.UpdateAgentEvaluationSet(ctx, gen.UpdateAgentEvaluationSetParams{ID: s.ID, Name: s.Name, Questions: s.Questions, UpdatedAt: s.UpdatedAt})
		return found(n, err)
	})
}

// DeleteAgentEvaluationSet implements feedback.Store.
func (f *Feedback) DeleteAgentEvaluationSet(ctx context.Context, id uuid.UUID, ev assistant.Event) error {
	return f.changes.inTx(ctx, ev, func(q *gen.Queries) error {
		return found(q.DeleteAgentEvaluationSet(ctx, id))
	})
}

// InsertEvaluation implements feedback.Store: under the advisory lock of
// the starter it counts their starts in the last hour and records a new
// one with the evaluation, so two replicas cannot both start the last
// allowed one. The starts are apart from the evaluations, so deleting an
// evaluation does not give its start back.
func (f *Feedback) InsertEvaluation(ctx context.Context, e feedback.Evaluation, perHour int, ev assistant.Event) error {
	err := f.changes.inTx(ctx, ev, func(q *gen.Queries) error {
		if err := q.LockRuns(ctx, "evaluations:"+e.StartedBy.String()); err != nil {
			return err
		}
		n, err := q.EvaluationStartsSince(ctx, gen.EvaluationStartsSinceParams{StartedBy: e.StartedBy, StartedAt: e.CreatedAt.Add(-feedback.LimitWindow)})
		if err != nil {
			return err
		}
		if n >= int64(perHour) {
			return fmt.Errorf("%w: at most %d evaluations an hour", assistant.ErrRateLimited, perHour)
		}
		if err := q.InsertEvaluationStart(ctx, gen.InsertEvaluationStartParams{StartedBy: e.StartedBy, StartedAt: e.CreatedAt}); err != nil {
			return err
		}
		err = q.InsertEvaluation(ctx, gen.InsertEvaluationParams{
			ID: e.ID, AssistantID: e.AssistantID, SetID: &e.SetID, SetName: e.SetName, Questions: e.Questions, CreatedAt: e.CreatedAt,
		})
		for i, s := range e.Sides {
			if err != nil {
				return err
			}
			err = q.InsertEvaluationSide(ctx, gen.InsertEvaluationSideParams{
				EvaluationID: e.ID, Side: int16(i), Version: version(s.Version),
				Provider: s.Settings.Provider, Model: s.Settings.Model, Instructions: s.Settings.Instructions,
			})
		}
		return err
	})
	// evaluations_one_running: one evaluation of an assistant runs at a time.
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == "23505" {
		return fmt.Errorf("%w: another evaluation of the assistant is running", assistant.ErrConflict)
	}
	return err
}

// Evaluations implements feedback.Store.
func (f *Feedback) Evaluations(ctx context.Context, assistantID, before uuid.UUID, limit int) ([]feedback.Evaluation, error) {
	rows, err := f.q(ctx).Evaluations(ctx, gen.EvaluationsParams{AssistantID: assistantID, ID: before, Limit: count(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]feedback.Evaluation, len(rows))
	ids := make([]uuid.UUID, len(rows))
	at := make(map[uuid.UUID]int, len(rows))
	for i, r := range rows {
		out[i], ids[i], at[r.ID] = toEvaluation(r), r.ID, i
	}
	sides, err := f.q(ctx).EvaluationSides(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, s := range sides {
		out[at[s.EvaluationID]].Sides[s.Side] = toSide(s)
	}
	return out, nil
}

// Evaluation implements feedback.EvaluationStore.
func (f *Feedback) Evaluation(ctx context.Context, id uuid.UUID) (feedback.Evaluation, error) {
	row, err := f.q(ctx).Evaluation(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return feedback.Evaluation{}, assistant.ErrNotFound
	}
	if err != nil {
		return feedback.Evaluation{}, err
	}
	e := toEvaluation(row)
	sides, err := f.q(ctx).EvaluationSides(ctx, []uuid.UUID{id})
	if err != nil {
		return feedback.Evaluation{}, err
	}
	for _, s := range sides {
		e.Sides[s.Side] = toSide(s)
	}
	answers, err := f.q(ctx).EvaluationAnswers(ctx, id)
	if err != nil {
		return feedback.Evaluation{}, err
	}
	e.Answers = make([]feedback.Answer, len(answers))
	for i, a := range answers {
		e.Answers[i] = feedback.Answer{
			Question: int(a.Question), Side: int(a.Side), Text: a.Text, State: chat.AnswerState(a.State),
			InputTokens: int(a.InputTokens), OutputTokens: int(a.OutputTokens), CostUSD: a.CostUsd,
		}
		if a.Problem != nil {
			e.Answers[i].Problem = chat.AnswerProblem(*a.Problem)
		}
	}
	return e, nil
}

func toEvaluation(r gen.AssistantEvaluation) feedback.Evaluation {
	e := feedback.Evaluation{
		ID: r.ID, AssistantID: r.AssistantID, SetName: r.SetName, Questions: r.Questions, State: feedback.State(r.State),
		CreatedAt: r.CreatedAt, FinishedAt: r.FinishedAt,
	}
	if r.SetID != nil {
		e.SetID = *r.SetID
	}
	return e
}

func toSide(s gen.AssistantEvaluationSide) feedback.Side {
	return feedback.Side{
		Version:  int(s.Version.Int32),
		Settings: feedback.Version{Provider: s.Provider, Model: s.Model, Instructions: s.Instructions},
	}
}

// DeleteAgentEvaluation implements feedback.Store.
func (f *Feedback) DeleteAgentEvaluation(ctx context.Context, id uuid.UUID, ev assistant.Event) error {
	return f.changes.inTx(ctx, ev, func(q *gen.Queries) error {
		return found(q.DeleteAgentEvaluation(ctx, id))
	})
}

// SaveAnswer implements feedback.EvaluationStore.
func (f *Feedback) SaveAnswer(ctx context.Context, evaluationID uuid.UUID, a feedback.Answer, runID uuid.UUID, ev assistant.Event) error {
	var problem *string
	if a.Problem != "" {
		problem = new(string(a.Problem))
	}
	return f.changes.inTx(ctx, ev, func(q *gen.Queries) error {
		return q.InsertEvaluationAnswer(ctx, gen.InsertEvaluationAnswerParams{
			EvaluationID: evaluationID, Question: safecast.IntToInt16(a.Question), Side: safecast.IntToInt16(a.Side),
			RunID: runID, Text: a.Text, State: string(a.State), Problem: problem,
		})
	})
}

// FinishEvaluation implements feedback.EvaluationStore.
func (f *Feedback) FinishEvaluation(ctx context.Context, id uuid.UUID, state feedback.State, at time.Time, ev assistant.Event) error {
	return f.changes.inTx(ctx, ev, func(q *gen.Queries) error {
		_, err := q.FinishEvaluation(ctx, gen.FinishEvaluationParams{ID: id, State: string(state), FinishedAt: &at})
		return err
	})
}

var (
	_ feedback.Store    = (*Feedback)(nil)
	_ feedback.History  = (*Feedback)(nil)
	_ feedback.OpenRuns = (*Store)(nil)
)
