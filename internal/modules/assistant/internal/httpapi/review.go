// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/review"
)

// GetAgentAnswerPreview implements api.StrictServerInterface.
func (h *Handlers) GetAgentAnswerPreview(
	ctx context.Context, r api.GetAgentAnswerPreviewRequestObject,
) (api.GetAgentAnswerPreviewResponseObject, error) {
	pv, err := h.review.Preview(ctx, uuid.UUID(r.AnswerId))
	if err != nil {
		return nil, err
	}
	return api.GetAgentAnswerPreview200JSONResponse(toPreview(pv)), nil
}

// DecideAgentAnswerPreview implements api.StrictServerInterface.
func (h *Handlers) DecideAgentAnswerPreview(
	ctx context.Context, r api.DecideAgentAnswerPreviewRequestObject,
) (api.DecideAgentAnswerPreviewResponseObject, error) {
	pv, err := h.review.Decide(ctx, uuid.UUID(r.AnswerId), r.Body.Post, r.Body.TextHash)
	if err != nil {
		return nil, err
	}
	return api.DecideAgentAnswerPreview200JSONResponse(toPreview(pv)), nil
}

func toPreview(pv review.Preview) api.AssistantAnswerPreview {
	out := api.AssistantAnswerPreview{
		AnswerId: types.UUID(pv.ReplyID), AgentId: types.UUID(pv.AssistantID), ChannelId: types.UUID(pv.ChannelID),
		Text: pv.Text, TextHash: pv.TextHash(), CreatedAt: pv.CreatedAt,
	}
	if pv.Decision != "" {
		out.Decision = new(api.AssistantAnswerPreviewDecision(pv.Decision))
		out.DecidedAt = new(pv.DecidedAt)
	}
	return out
}
