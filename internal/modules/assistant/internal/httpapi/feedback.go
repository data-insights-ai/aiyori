// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/feedback"
)

// RateAnswer implements api.StrictServerInterface.
func (h *Handlers) RateAnswer(ctx context.Context, r api.RateAnswerRequestObject) (api.RateAnswerResponseObject, error) {
	in := feedback.NewRating{Helpful: r.Body.Helpful}
	if r.Body.Reason != nil {
		in.Reason = feedback.Reason(*r.Body.Reason)
	}
	rating, err := h.feedback.Rate(ctx, uuid.UUID(r.AnswerId), in)
	if err != nil {
		return nil, err
	}
	return api.RateAnswer200JSONResponse(toRating(rating)), nil
}

// DeleteAnswerRating implements api.StrictServerInterface.
func (h *Handlers) DeleteAnswerRating(ctx context.Context, r api.DeleteAnswerRatingRequestObject) (api.DeleteAnswerRatingResponseObject, error) {
	if err := h.feedback.Unrate(ctx, uuid.UUID(r.AnswerId)); err != nil {
		return nil, err
	}
	return api.DeleteAnswerRating204Response{}, nil
}

// ListMyAnswerRatings implements api.StrictServerInterface.
func (h *Handlers) ListMyAnswerRatings(ctx context.Context, r api.ListMyAnswerRatingsRequestObject) (api.ListMyAnswerRatingsResponseObject, error) {
	ids := make([]uuid.UUID, len(r.Params.AnswerId))
	for i, id := range r.Params.AnswerId {
		ids[i] = uuid.UUID(id)
	}
	ratings, err := h.feedback.MyRatings(ctx, ids)
	if err != nil {
		return nil, err
	}
	return api.ListMyAnswerRatings200JSONResponse{Items: mapped(ratings, toRating)}, nil
}

func toRating(r feedback.Rating) api.AnswerRating {
	out := api.AnswerRating{
		AnswerId: types.UUID(r.AnswerID), AssistantId: types.UUID(r.AssistantID), Helpful: r.Helpful, RatedAt: r.RatedAt.UTC(),
		Version: positive(r.Version),
	}
	if r.Reason != "" {
		out.Reason = new(api.AnswerRatingReason(r.Reason))
	}
	return out
}

// ListAgentVersions implements api.StrictServerInterface.
func (h *Handlers) ListAgentVersions(ctx context.Context, r api.ListAgentVersionsRequestObject) (api.ListAgentVersionsResponseObject, error) {
	page, err := h.feedback.Versions(ctx, uuid.UUID(r.AgentId), maybe.Value(r.Params.Cursor), maybe.Value(r.Params.Limit))
	if err != nil {
		return nil, h.hosted(ctx, r.AgentId, err)
	}
	out := api.AssistantVersionList{Items: make([]api.AssistantVersion, len(page.Items)), NextCursor: optional(page.Next)}
	for i, v := range page.Items {
		out.Items[i] = api.AssistantVersion{
			Version: v.Version, Provider: v.Provider, Model: v.Model, Instructions: v.Instructions,
			Browser: v.Browser, Workspace: v.Workspace, Web: v.Web, CreatedAt: v.CreatedAt.UTC(),
			Current: v.Current, Answers: v.Answers, Failed: v.Failed, CostUsd: v.CostUSD, Helpful: v.Helpful, Unhelpful: v.Unhelpful,
		}
		out.Items[i].Reasons.Wrong = v.Reasons[feedback.ReasonWrong]
		out.Items[i].Reasons.Incomplete = v.Reasons[feedback.ReasonIncomplete]
		out.Items[i].Reasons.Unclear = v.Reasons[feedback.ReasonUnclear]
		out.Items[i].Reasons.OffTopic = v.Reasons[feedback.ReasonOffTopic]
		out.Items[i].Reasons.Other = v.Reasons[feedback.ReasonOther]
	}
	return api.ListAgentVersions200JSONResponse(out), nil
}

// positive is n as an optional field: absent unless above 0.
func positive(n int) *int {
	if n <= 0 {
		return nil
	}
	return &n
}
