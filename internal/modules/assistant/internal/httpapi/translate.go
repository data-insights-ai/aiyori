// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// TranslateMessage implements api.StrictServerInterface.
func (h *Handlers) TranslateMessage(ctx context.Context, req api.TranslateMessageRequestObject) (api.TranslateMessageResponseObject, error) {
	t, err := h.service.Translate(ctx, assistant.TranslationRequest{
		MessageID: uuid.UUID(req.MessageId), Thread: maybe.Value(req.Body.Thread), Language: req.Body.Language,
	})
	if err != nil {
		return nil, err
	}
	var out api.TranslationResult
	out.AssistantId, out.AnswerId, out.Problem = started(t.AssistantID, t.AnswerID, t.Problem)
	return api.TranslateMessage200JSONResponse(out), nil
}

// machineTranslation marks an answer that is a translation; nil for any
// other.
func machineTranslation(a assistant.CommandAnswer) *api.MachineTranslation {
	t, ok := a.Translation()
	if !ok {
		return nil
	}
	return &api.MachineTranslation{MessageId: types.UUID(t.MessageID), Thread: t.Thread, Language: t.Language}
}
