// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"fmt"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/feedback"
)

// ListEvaluationSets implements api.StrictServerInterface.
func (h *Handlers) ListEvaluationSets(ctx context.Context, r api.ListEvaluationSetsRequestObject) (api.ListEvaluationSetsResponseObject, error) {
	sets, err := h.feedback.EvaluationSets(ctx, uuid.UUID(r.AssistantId))
	if err != nil {
		return nil, err
	}
	return api.ListEvaluationSets200JSONResponse{Items: mapped(sets, toSet)}, nil
}

// CreateEvaluationSet implements api.StrictServerInterface.
func (h *Handlers) CreateEvaluationSet(ctx context.Context, r api.CreateEvaluationSetRequestObject) (api.CreateEvaluationSetResponseObject, error) {
	s, err := h.feedback.CreateEvaluationSet(ctx, uuid.UUID(r.AssistantId), feedback.NewEvaluationSet{Name: r.Body.Name, Questions: r.Body.Questions})
	if err != nil {
		return nil, err
	}
	return api.CreateEvaluationSet201JSONResponse(toSet(s)), nil
}

// UpdateEvaluationSet implements api.StrictServerInterface.
func (h *Handlers) UpdateEvaluationSet(ctx context.Context, r api.UpdateEvaluationSetRequestObject) (api.UpdateEvaluationSetResponseObject, error) {
	set := feedback.NewEvaluationSet{Name: r.Body.Name, Questions: r.Body.Questions}
	s, err := h.feedback.UpdateEvaluationSet(ctx, uuid.UUID(r.AssistantId), uuid.UUID(r.SetId), set)
	if err != nil {
		return nil, err
	}
	return api.UpdateEvaluationSet200JSONResponse(toSet(s)), nil
}

// DeleteEvaluationSet implements api.StrictServerInterface.
func (h *Handlers) DeleteEvaluationSet(ctx context.Context, r api.DeleteEvaluationSetRequestObject) (api.DeleteEvaluationSetResponseObject, error) {
	if err := h.feedback.DeleteEvaluationSet(ctx, uuid.UUID(r.AssistantId), uuid.UUID(r.SetId)); err != nil {
		return nil, err
	}
	return api.DeleteEvaluationSet204Response{}, nil
}

func toSet(s feedback.EvaluationSet) api.EvaluationSet {
	return api.EvaluationSet{
		Id: types.UUID(s.ID), AssistantId: types.UUID(s.AssistantID), Name: s.Name, Questions: s.Questions,
		CreatedAt: s.CreatedAt.UTC(), UpdatedAt: s.UpdatedAt.UTC(),
	}
}

// StartEvaluation implements api.StrictServerInterface.
func (h *Handlers) StartEvaluation(ctx context.Context, r api.StartEvaluationRequestObject) (api.StartEvaluationResponseObject, error) {
	in := feedback.NewEvaluation{SetID: uuid.UUID(r.Body.SetId)}
	if len(r.Body.Sides) != len(in.Sides) {
		return nil, fmt.Errorf("%w: sides: two", assistant.ErrInvalidInput)
	}
	for i, s := range r.Body.Sides {
		in.Sides[i].Version = maybe.Value(s.Version)
		if c := s.Candidate; c != nil {
			in.Sides[i].Candidate = &feedback.Version{Provider: c.Provider, Model: c.Model, Instructions: c.Instructions}
		}
	}
	e, err := h.feedback.StartEvaluation(ctx, uuid.UUID(r.AssistantId), in)
	if err != nil {
		return nil, err
	}
	return api.StartEvaluation202JSONResponse(toEvaluation(e)), nil
}

// ListEvaluations implements api.StrictServerInterface.
func (h *Handlers) ListEvaluations(ctx context.Context, r api.ListEvaluationsRequestObject) (api.ListEvaluationsResponseObject, error) {
	page, err := h.feedback.Evaluations(ctx, uuid.UUID(r.AssistantId), maybe.Value(r.Params.Cursor), maybe.Value(r.Params.Limit))
	if err != nil {
		return nil, err
	}
	return api.ListEvaluations200JSONResponse{Items: mapped(page.Items, toEvaluation), NextCursor: optional(page.Next)}, nil
}

// GetEvaluation implements api.StrictServerInterface.
func (h *Handlers) GetEvaluation(ctx context.Context, r api.GetEvaluationRequestObject) (api.GetEvaluationResponseObject, error) {
	e, err := h.feedback.Evaluation(ctx, uuid.UUID(r.AssistantId), uuid.UUID(r.EvaluationId))
	if err != nil {
		return nil, err
	}
	return api.GetEvaluation200JSONResponse(toEvaluation(e)), nil
}

// DeleteEvaluation implements api.StrictServerInterface.
func (h *Handlers) DeleteEvaluation(ctx context.Context, r api.DeleteEvaluationRequestObject) (api.DeleteEvaluationResponseObject, error) {
	if err := h.feedback.DeleteEvaluation(ctx, uuid.UUID(r.AssistantId), uuid.UUID(r.EvaluationId)); err != nil {
		return nil, err
	}
	return api.DeleteEvaluation204Response{}, nil
}

func toEvaluation(e feedback.Evaluation) api.Evaluation {
	out := api.Evaluation{
		Id: types.UUID(e.ID), AssistantId: types.UUID(e.AssistantID), SetName: e.SetName, Questions: e.Questions,
		State: api.EvaluationState(e.State), CreatedAt: e.CreatedAt.UTC(), FinishedAt: e.FinishedAt,
		Sides: make([]api.EvaluationSide, len(e.Sides)), Answers: make([]api.EvaluationAnswer, len(e.Answers)),
	}
	if e.SetID != (uuid.UUID{}) {
		out.SetId = new(types.UUID(e.SetID))
	}
	cost := e.Cost()
	for i, s := range e.Sides {
		out.Sides[i] = api.EvaluationSide{
			Version: positive(s.Version), Provider: s.Settings.Provider, Model: s.Settings.Model, Instructions: s.Settings.Instructions, CostUsd: cost[i],
		}
	}
	for i, a := range e.Answers {
		out.Answers[i] = api.EvaluationAnswer{
			Question: a.Question, Side: a.Side, Markdown: a.Text, State: api.EvaluationAnswerState(a.State),
			InputTokens: a.InputTokens, OutputTokens: a.OutputTokens, CostUsd: a.CostUSD,
		}
		if a.Problem != "" {
			out.Answers[i].Problem = new(api.EvaluationAnswerProblem(a.Problem))
		}
	}
	return out
}
