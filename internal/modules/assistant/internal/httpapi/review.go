// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/review"
)

// GetAssistantAnswerPreview implements api.StrictServerInterface.
func (h *Handlers) GetAssistantAnswerPreview(
	ctx context.Context, r api.GetAssistantAnswerPreviewRequestObject,
) (api.GetAssistantAnswerPreviewResponseObject, error) {
	pv, err := h.review.Preview(ctx, uuid.UUID(r.AnswerId))
	if err != nil {
		return nil, err
	}
	return api.GetAssistantAnswerPreview200JSONResponse(toPreview(pv)), nil
}

// DecideAssistantAnswerPreview implements api.StrictServerInterface.
func (h *Handlers) DecideAssistantAnswerPreview(
	ctx context.Context, r api.DecideAssistantAnswerPreviewRequestObject,
) (api.DecideAssistantAnswerPreviewResponseObject, error) {
	pv, err := h.review.Decide(ctx, uuid.UUID(r.AnswerId), r.Body.Post, r.Body.TextHash)
	if err != nil {
		return nil, err
	}
	return api.DecideAssistantAnswerPreview200JSONResponse(toPreview(pv)), nil
}

func toPreview(pv review.Preview) api.AssistantAnswerPreview {
	out := api.AssistantAnswerPreview{
		AnswerId: types.UUID(pv.ReplyID), AssistantId: types.UUID(pv.AssistantID), ChannelId: types.UUID(pv.ChannelID),
		Text: pv.Text, TextHash: pv.TextHash(), CreatedAt: pv.CreatedAt,
	}
	if pv.Decision != "" {
		out.Decision = new(api.AssistantAnswerPreviewDecision(pv.Decision))
		out.DecidedAt = new(pv.DecidedAt)
	}
	return out
}
