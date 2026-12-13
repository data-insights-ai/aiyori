// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/feedback"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres/gen"
)

// VersionsOf implements feedback.History.
func (f *Feedback) VersionsOf(ctx context.Context, assistantIDs []uuid.UUID) ([]feedback.SavedVersion, error) {
	rows, err := f.q(ctx).VersionsOf(ctx, assistantIDs)
	if err != nil {
		return nil, err
	}
	out := make([]feedback.SavedVersion, len(rows))
	for i, r := range rows {
		out[i] = feedback.SavedVersion{
			AssistantID: r.AssistantID, Version: int(r.Version), Provider: r.Provider, Model: r.Model, Instructions: r.Instructions,
			Browser: r.Browser, Workspace: r.Workspace, Web: r.Web, CreatedAt: r.CreatedAt,
		}
	}
	return out, nil
}

// EvaluationSetsOf implements feedback.History.
func (f *Feedback) EvaluationSetsOf(ctx context.Context, assistantIDs []uuid.UUID) ([]feedback.EvaluationSet, error) {
	rows, err := f.q(ctx).EvaluationSetsOf(ctx, assistantIDs)
	if err != nil {
		return nil, err
	}
	out := make([]feedback.EvaluationSet, len(rows))
	for i, r := range rows {
		out[i] = toSet(r)
	}
	return out, nil
}

// EvaluationsOf implements feedback.History: three queries for any
// number of evaluations.
func (f *Feedback) EvaluationsOf(ctx context.Context, assistantIDs []uuid.UUID) ([]feedback.Evaluation, error) {
	rows, err := f.q(ctx).EvaluationsOf(ctx, assistantIDs)
	if err != nil || len(rows) == 0 {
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
	answers, err := f.q(ctx).EvaluationAnswersOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, a := range answers {
		e := &out[at[a.EvaluationID]]
		answer := feedback.Answer{
			Question: int(a.Question), Side: int(a.Side), Text: a.Text, State: chat.AnswerState(a.State),
			InputTokens: int(a.InputTokens), OutputTokens: int(a.OutputTokens), CostUSD: a.CostUsd,
		}
		if a.Problem != nil {
			answer.Problem = chat.AnswerProblem(*a.Problem)
		}
		e.Answers = append(e.Answers, answer)
	}
	return out, nil
}

// DeleteAssistantFeedback implements feedback.History, in one transaction.
func (f *Feedback) DeleteAssistantFeedback(ctx context.Context, assistantIDs []uuid.UUID) error {
	return f.changes.db.InTx(ctx, func(ctx context.Context) error {
		q := f.q(ctx)
		if err := q.DeleteEvaluationsOf(ctx, assistantIDs); err != nil {
			return err
		}
		if err := q.DeleteEvaluationSetsOf(ctx, assistantIDs); err != nil {
			return err
		}
		return q.DeleteOlderVersionsOf(ctx, assistantIDs)
	})
}

// ExpireEvaluations implements feedback.History.
func (f *Feedback) ExpireEvaluations(ctx context.Context, before time.Time, limit int) (int, error) {
	n, err := f.q(ctx).ExpireEvaluations(ctx, gen.ExpireEvaluationsParams{Before: before, Batch: int64(limit)})
	return int(n), err
}
