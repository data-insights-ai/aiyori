// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/feedback"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Feedback implements feedback.Store and feedback.History on the
// schema assistant: the ratings, the versions' results, the evaluation
// sets and the evaluations.
type Feedback struct {
	changes changes
}

// NewFeedback returns the store on a pool or a connection: a change and
// its event are one transaction. The work role passes WithOutbox too, as
// its answers tell the owner's browsers.
func NewFeedback(db *pgxbackend.Pool, opts ...Option,
) *Feedback {
	return &Feedback{changes: newChanges(db, opts)}
}

// RatedRun implements feedback.Store.
func (f *Feedback) RatedRun(ctx context.Context, answerID uuid.UUID) (feedback.RatedRun, error) {
	row, err := f.q(ctx).RatedRun(ctx, answerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return feedback.RatedRun{}, assistant.ErrNotFound
	}
	return feedback.RatedRun{
		ID: row.ID, AssistantID: row.AssistantID, ChannelID: maybe.Value(row.ChannelID), RequestedBy: row.RequestedBy,
		Version: int(row.AssistantVersion.Int32), Trigger: runs.Trigger(row.Trigger), State: chat.AnswerState(row.State),
	}, err
}

// SaveRating implements feedback.Store.
func (f *Feedback) SaveRating(ctx context.Context, r feedback.Rating, evs []assistant.Event) error {
	return f.changes.inTxAll(ctx, evs, func(q *gen.Queries) error {
		return q.UpsertRating(ctx, gen.UpsertRatingParams{
			ID: r.ID, RunID: r.AnswerID, RaterID: &r.RaterID, Helpful: r.Helpful, Reason: reason(r.Reason), RatedAt: r.RatedAt,
		})
	})
}

// DeleteRating implements feedback.Store.
func (f *Feedback) DeleteRating(ctx context.Context, answerID, raterID uuid.UUID, evs []assistant.Event) error {
	return f.changes.inTxAll(ctx, evs, func(q *gen.Queries) error {
		return found(q.DeleteRating(ctx, gen.DeleteRatingParams{RunID: answerID, RaterID: &raterID}))
	})
}

// RatingsOf implements feedback.Store.
func (f *Feedback) RatingsOf(ctx context.Context, raterID uuid.UUID, answerIDs []uuid.UUID) ([]feedback.Rating, error) {
	rows, err := f.q(ctx).RatingsOfAnswers(ctx, gen.RatingsOfAnswersParams{RaterID: &raterID, AnswerIds: answerIDs})
	if err != nil {
		return nil, err
	}
	out := make([]feedback.Rating, len(rows))
	for i, row := range rows {
		out[i] = toRating(gen.RatingsByRaterRow(row), raterID)
	}
	return out, nil
}

// RatingsByRater implements feedback.RatingHistory.
func (f *Feedback) RatingsByRater(ctx context.Context, raterID, before uuid.UUID, limit int) ([]feedback.Rating, error) {
	rows, err := f.q(ctx).RatingsByRater(ctx, gen.RatingsByRaterParams{RaterID: &raterID, ID: before, Limit: count(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]feedback.Rating, len(rows))
	for i, row := range rows {
		out[i] = toRating(row, raterID)
	}
	return out, nil
}

// DeleteRatingsOf implements feedback.RatingHistory.
func (f *Feedback) DeleteRatingsOf(ctx context.Context, raterID uuid.UUID) (int, error) {
	n, err := f.q(ctx).DeleteRatingsOf(ctx, &raterID)
	return int(n), err
}

// EvaluationStartsOf implements feedback.History.
func (f *Feedback) EvaluationStartsOf(ctx context.Context, userID uuid.UUID) ([]time.Time, error) {
	return f.q(ctx).EvaluationStartsOf(ctx, userID)
}

// DeleteEvaluationStartsOf implements feedback.History.
func (f *Feedback) DeleteEvaluationStartsOf(ctx context.Context, userID uuid.UUID) error {
	return f.q(ctx).DeleteEvaluationStartsOf(ctx, userID)
}

// ExpireEvaluationStarts implements feedback.History.
func (f *Feedback) ExpireEvaluationStarts(ctx context.Context, before time.Time) (int, error) {
	n, err := f.q(ctx).ExpireEvaluationStarts(ctx, before)
	return int(n), err
}

// ForgetRatersBefore implements feedback.RatingHistory.
func (f *Feedback) ForgetRatersBefore(ctx context.Context, before time.Time, limit int) (int, error) {
	n, err := f.q(ctx).ForgetRatersBefore(ctx, gen.ForgetRatersBeforeParams{Before: before, Batch: int64(limit)})
	return int(n), err
}

func toRating(row gen.RatingsByRaterRow, raterID uuid.UUID) feedback.Rating {
	r := feedback.Rating{
		ID: row.ID, AnswerID: row.RunID, AssistantID: row.AssistantID, RaterID: raterID, Version: int(row.AssistantVersion.Int32),
		Helpful: row.Helpful, RatedAt: row.RatedAt,
	}
	if row.Reason != nil {
		r.Reason = feedback.Reason(*row.Reason)
	}
	return r
}

func reason(r feedback.Reason) *string {
	if r == "" {
		return nil
	}
	return new(string(r))
}

// VersionResults implements feedback.Store.
func (f *Feedback) VersionResults(ctx context.Context, assistantID uuid.UUID, before, limit int) ([]feedback.VersionResult, error) {
	rows, err := f.q(ctx).VersionResults(ctx, gen.VersionResultsParams{AssistantID: assistantID, Before: count(before), Lim: count(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]feedback.VersionResult, len(rows))
	for i, r := range rows {
		out[i] = feedback.VersionResult{
			Version: int(r.Version), Provider: r.Provider, Model: r.Model, Instructions: r.Instructions,
			Browser: r.Browser, Workspace: r.Workspace, Web: r.Web, CreatedAt: r.CreatedAt,
			Answers: int(r.Answers), Failed: int(r.Failed), CostUSD: r.CostUsd, Helpful: int(r.Helpful), Unhelpful: int(r.Unhelpful),
			Reasons: map[feedback.Reason]int{
				feedback.ReasonWrong: int(r.Wrong), feedback.ReasonIncomplete: int(r.Incomplete), feedback.ReasonUnclear: int(r.Unclear),
				feedback.ReasonOffTopic: int(r.OffTopic), feedback.ReasonOther: int(r.Other),
			},
		}
	}
	return out, nil
}

// Version implements feedback.Store.
func (f *Feedback) Version(ctx context.Context, assistantID uuid.UUID, v int) (feedback.Version, error) {
	row, err := f.q(ctx).Version(ctx, gen.VersionParams{AssistantID: assistantID, Version: count(v)})
	if errors.Is(err, pgx.ErrNoRows) {
		return feedback.Version{}, assistant.ErrNotFound
	}
	return feedback.Version{Provider: row.Provider, Model: row.Model, Instructions: row.Instructions}, err
}
