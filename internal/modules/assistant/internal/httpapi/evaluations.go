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

// ListAgentEvaluationSets implements api.StrictServerInterface.
func (h *Handlers) ListAgentEvaluationSets(ctx context.Context, r api.ListAgentEvaluationSetsRequestObject) (api.ListAgentEvaluationSetsResponseObject, error) {
	sets, err := h.feedback.EvaluationSets(ctx, uuid.UUID(r.AgentId))
	if err != nil {
		return nil, h.hosted(ctx, r.AgentId, err)
	}
	return api.ListAgentEvaluationSets200JSONResponse{Items: mapped(sets, toSet)}, nil
}

// CreateAgentEvaluationSet implements api.StrictServerInterface.
func (h *Handlers) CreateAgentEvaluationSet(
	ctx context.Context, r api.CreateAgentEvaluationSetRequestObject,
) (api.CreateAgentEvaluationSetResponseObject, error) {
	s, err := h.feedback.CreateAgentEvaluationSet(ctx, uuid.UUID(r.AgentId), feedback.NewEvaluationSet{Name: r.Body.Name, Questions: r.Body.Questions})
	if err != nil {
		return nil, h.hosted(ctx, r.AgentId, err)
	}
	return api.CreateAgentEvaluationSet201JSONResponse(toSet(s)), nil
}

// UpdateAgentEvaluationSet implements api.StrictServerInterface.
func (h *Handlers) UpdateAgentEvaluationSet(
	ctx context.Context, r api.UpdateAgentEvaluationSetRequestObject,
) (api.UpdateAgentEvaluationSetResponseObject, error) {
	set := feedback.NewEvaluationSet{Name: r.Body.Name, Questions: r.Body.Questions}
	s, err := h.feedback.UpdateAgentEvaluationSet(ctx, uuid.UUID(r.AgentId), uuid.UUID(r.SetId), set)
	if err != nil {
		return nil, h.hosted(ctx, r.AgentId, err)
	}
	return api.UpdateAgentEvaluationSet200JSONResponse(toSet(s)), nil
}

// DeleteAgentEvaluationSet implements api.StrictServerInterface.
func (h *Handlers) DeleteAgentEvaluationSet(
	ctx context.Context, r api.DeleteAgentEvaluationSetRequestObject,
) (api.DeleteAgentEvaluationSetResponseObject, error) {
	if err := h.feedback.DeleteAgentEvaluationSet(ctx, uuid.UUID(r.AgentId), uuid.UUID(r.SetId)); err != nil {
		return nil, h.hosted(ctx, r.AgentId, err)
	}
	return api.DeleteAgentEvaluationSet204Response{}, nil
}

func toSet(s feedback.EvaluationSet) api.EvaluationSet {
	return api.EvaluationSet{
		Id: types.UUID(s.ID), AssistantId: types.UUID(s.AssistantID), Name: s.Name, Questions: s.Questions,
		CreatedAt: s.CreatedAt.UTC(), UpdatedAt: s.UpdatedAt.UTC(),
	}
}

// StartAgentEvaluation implements api.StrictServerInterface.
func (h *Handlers) StartAgentEvaluation(ctx context.Context, r api.StartAgentEvaluationRequestObject) (api.StartAgentEvaluationResponseObject, error) {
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
	e, err := h.feedback.StartAgentEvaluation(ctx, uuid.UUID(r.AgentId), in)
	if err != nil {
		return nil, h.hosted(ctx, r.AgentId, err)
	}
	return api.StartAgentEvaluation202JSONResponse(toEvaluation(e)), nil
}

// ListAgentEvaluations implements api.StrictServerInterface.
func (h *Handlers) ListAgentEvaluations(ctx context.Context, r api.ListAgentEvaluationsRequestObject) (api.ListAgentEvaluationsResponseObject, error) {
	page, err := h.feedback.Evaluations(ctx, uuid.UUID(r.AgentId), maybe.Value(r.Params.Cursor), maybe.Value(r.Params.Limit))
	if err != nil {
		return nil, h.hosted(ctx, r.AgentId, err)
	}
	return api.ListAgentEvaluations200JSONResponse{Items: mapped(page.Items, toEvaluation), NextCursor: optional(page.Next)}, nil
}

// GetAgentEvaluation implements api.StrictServerInterface.
func (h *Handlers) GetAgentEvaluation(ctx context.Context, r api.GetAgentEvaluationRequestObject) (api.GetAgentEvaluationResponseObject, error) {
	e, err := h.feedback.Evaluation(ctx, uuid.UUID(r.AgentId), uuid.UUID(r.EvaluationId))
	if err != nil {
		return nil, h.hosted(ctx, r.AgentId, err)
	}
	return api.GetAgentEvaluation200JSONResponse(toEvaluation(e)), nil
}

// DeleteAgentEvaluation implements api.StrictServerInterface.
func (h *Handlers) DeleteAgentEvaluation(ctx context.Context, r api.DeleteAgentEvaluationRequestObject) (api.DeleteAgentEvaluationResponseObject, error) {
	if err := h.feedback.DeleteAgentEvaluation(ctx, uuid.UUID(r.AgentId), uuid.UUID(r.EvaluationId)); err != nil {
		return nil, h.hosted(ctx, r.AgentId, err)
	}
	return api.DeleteAgentEvaluation204Response{}, nil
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
