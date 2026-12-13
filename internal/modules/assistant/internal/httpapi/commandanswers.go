// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// GetCommandAnswer implements api.StrictServerInterface.
func (h *Handlers) GetCommandAnswer(ctx context.Context, req api.GetCommandAnswerRequestObject) (api.GetCommandAnswerResponseObject, error) {
	a, err := h.service.CommandAnswer(ctx, uuid.UUID(req.AnswerId))
	if err != nil {
		return nil, err
	}
	out := api.CommandAnswer{
		Id: types.UUID(a.ID), AssistantId: types.UUID(a.AssistantID), State: api.CommandAnswerState(a.State), Markdown: a.Markdown,
	}
	if a.Problem != "" {
		out.Problem = new(api.CommandProblem(a.Problem))
	}
	out.Translation = machineTranslation(a)
	return api.GetCommandAnswer200JSONResponse(out), nil
}

// DismissCommandAnswer implements api.StrictServerInterface.
func (h *Handlers) DismissCommandAnswer(ctx context.Context, req api.DismissCommandAnswerRequestObject) (api.DismissCommandAnswerResponseObject, error) {
	if err := h.service.DismissCommandAnswer(ctx, uuid.UUID(req.AnswerId)); err != nil {
		return nil, err
	}
	return api.DismissCommandAnswer204Response{}, nil
}
