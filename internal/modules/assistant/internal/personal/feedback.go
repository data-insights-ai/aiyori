// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package personal

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/feedback"
)

// AssistantAccounts lists the assistants' accounts; the identity service
// answers it.
type AssistantAccounts interface {
	AssistantAccounts(ctx context.Context) ([]identity.User, error)
}

// FeedbackRecords is the assistant part's view of the feedback on assistants: a
// person's ratings, and what their own assistants keep of their writing,
// as the export shows them, their deletion with the account and their
// retention.
type FeedbackRecords struct {
	Records  *feedback.Records
	Accounts AssistantAccounts
}

// RatingsOf implements Feedback.
func (a FeedbackRecords) RatingsOf(ctx context.Context, userID uuid.UUID) ([]AnswerRating, error) {
	ratings, err := a.Records.RatingsBy(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]AnswerRating, len(ratings))
	for i, r := range ratings {
		out[i] = AnswerRating{
			AnswerID: r.AnswerID, AssistantID: r.AssistantID, Version: r.Version, Helpful: r.Helpful, Reason: string(r.Reason), RatedAt: r.RatedAt,
		}
	}
	return out, nil
}

// EraseRatings implements Feedback.
func (a FeedbackRecords) EraseRatings(ctx context.Context, userID uuid.UUID) error {
	return a.Records.Erase(ctx, userID)
}

// ForgetRatersBefore implements Feedback.
func (a FeedbackRecords) ForgetRatersBefore(ctx context.Context, before time.Time) (int, error) {
	return a.Records.ForgetBefore(ctx, before)
}

// AssistantFeedbackOf implements Feedback.
func (a FeedbackRecords) AssistantFeedbackOf(ctx context.Context, userID uuid.UUID) (AssistantFeedback, error) {
	own, err := a.owned(ctx, userID)
	if err != nil {
		return AssistantFeedback{}, err
	}
	data, err := a.Records.AssistantsData(ctx, own)
	if err != nil {
		return AssistantFeedback{}, err
	}
	starts, err := a.Records.StartsBy(ctx, userID)
	if err != nil {
		return AssistantFeedback{}, err
	}
	out := AssistantFeedback{
		Versions: make([]AssistantVersion, len(data.Versions)), Sets: make([]EvaluationSet, len(data.Sets)),
		Evaluations: make([]Evaluation, len(data.Evaluations)), EvaluationStarts: starts,
	}
	for i, v := range data.Versions {
		out.Versions[i] = AssistantVersion(v)
	}
	for i, s := range data.Sets {
		out.Sets[i] = EvaluationSet(s)
	}
	for i, e := range data.Evaluations {
		out.Evaluations[i] = exportedEvaluation(e)
	}
	return out, nil
}

func exportedEvaluation(e feedback.Evaluation) Evaluation {
	out := Evaluation{
		ID: e.ID, AssistantID: e.AssistantID, SetID: e.SetID, SetName: e.SetName, Questions: e.Questions, State: string(e.State),
		CreatedAt: e.CreatedAt, FinishedAt: e.FinishedAt, Answers: make([]EvaluationAnswer, len(e.Answers)),
	}
	for i, s := range e.Sides {
		out.Sides[i] = EvaluationSide{
			Version: s.Version, Provider: s.Settings.Provider, Model: s.Settings.Model, Instructions: s.Settings.Instructions,
		}
	}
	for i, a := range e.Answers {
		out.Answers[i] = EvaluationAnswer{
			Question: a.Question, Side: a.Side, Text: a.Text, State: string(a.State), Problem: string(a.Problem),
			InputTokens: a.InputTokens, OutputTokens: a.OutputTokens, CostUSD: a.CostUSD,
		}
	}
	return out
}

// OwnedAssistants implements Feedback.
func (a FeedbackRecords) OwnedAssistants(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	return a.owned(ctx, userID)
}

// EraseAssistantFeedback implements Feedback.
func (a FeedbackRecords) EraseAssistantFeedback(ctx context.Context, assistantIDs []uuid.UUID) error {
	return a.Records.EraseAssistants(ctx, assistantIDs)
}

// ExpireEvaluationsBefore implements Feedback.
func (a FeedbackRecords) ExpireEvaluationsBefore(ctx context.Context, before time.Time) (int, error) {
	return a.Records.ExpireBefore(ctx, before)
}

// ExpireEvaluationStarts implements Feedback.
func (a FeedbackRecords) ExpireEvaluationStarts(ctx context.Context, now time.Time) (int, error) {
	return a.Records.ExpireStarts(ctx, now)
}

// owned are the ids of the assistants the person owns.
func (a FeedbackRecords) owned(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	accounts, err := a.Accounts.AssistantAccounts(ctx)
	if err != nil {
		return nil, err
	}
	var out []uuid.UUID
	for _, u := range accounts {
		if u.OwnerID != nil && *u.OwnerID == userID {
			out = append(out, u.ID)
		}
	}
	return out, nil
}
