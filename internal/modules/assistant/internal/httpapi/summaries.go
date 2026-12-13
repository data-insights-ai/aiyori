// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/summaries"
)

// ListConversationSummaries implements api.StrictServerInterface.
func (h *Handlers) ListConversationSummaries(
	ctx context.Context, req api.ListConversationSummariesRequestObject,
) (api.ListConversationSummariesResponseObject, error) {
	summaries, err := h.summaries.ConversationSummaries(ctx, uuid.UUID(req.ChannelId))
	if err != nil {
		return nil, err
	}
	out := api.ConversationSummaryList{Items: make([]api.ConversationSummary, len(summaries))}
	for i, s := range summaries {
		out.Items[i] = summaryOf(s)
	}
	return api.ListConversationSummaries200JSONResponse(out), nil
}

// ResetConversationSummaries implements api.StrictServerInterface.
func (h *Handlers) ResetConversationSummaries(
	ctx context.Context, req api.ResetConversationSummariesRequestObject,
) (api.ResetConversationSummariesResponseObject, error) {
	if err := h.summaries.ResetConversationSummaries(ctx, uuid.UUID(req.ChannelId)); err != nil {
		return nil, err
	}
	return api.ResetConversationSummaries204Response{}, nil
}

// summaryOf is a summary as the contract shows it.
func summaryOf(s summaries.Summary) api.ConversationSummary {
	return api.ConversationSummary{
		AssistantId: types.UUID(s.AssistantID), ChannelId: types.UUID(s.ChannelID), Text: s.Text, Messages: len(s.Messages),
		ThroughId: types.UUID(s.Through), UpdatedAt: s.UpdatedAt.UTC(),
	}
}
