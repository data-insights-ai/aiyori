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

// ReviseDraft implements api.StrictServerInterface.
func (h *Handlers) ReviseDraft(ctx context.Context, req api.ReviseDraftRequestObject) (api.ReviseDraftResponseObject, error) {
	b := req.Body
	ask := assistant.DraftAsk{
		Text: b.Draft, Preset: assistant.DraftPreset(maybe.Value(b.Preset)), Language: maybe.Value(b.Language), Instruction: maybe.Value(b.Instruction),
	}
	for _, c := range maybe.Value(b.Context) {
		ask.Context = append(ask.Context, assistant.DraftContext(c))
	}
	r, err := h.service.ReviseDraft(ctx, assistant.DraftRevisionRequest{
		ChannelID: uuid.UUID(req.ChannelId), ThreadRootID: uuid.UUID(maybe.Value(b.ThreadRootId)), AssistantID: uuid.UUID(maybe.Value(b.AssistantId)), Ask: ask,
	})
	if err != nil {
		return nil, err
	}
	var out api.DraftRevisionResult
	out.AssistantId, out.AnswerId, out.Problem = started(r.AssistantID, r.AnswerID, r.Problem)
	return api.ReviseDraft200JSONResponse(out), nil
}

// started is a private answer as it starts: the assistant, the answer and
// the problem, each absent when zero.
func started(assistantID, answerID uuid.UUID, problem string) (*types.UUID, *types.UUID, *api.CommandProblem) {
	var a, b *types.UUID
	var p *api.CommandProblem
	if assistantID != (uuid.UUID{}) {
		a = new(types.UUID(assistantID))
	}
	if answerID != (uuid.UUID{}) {
		b = new(types.UUID(answerID))
	}
	if problem != "" {
		p = new(api.CommandProblem(problem))
	}
	return a, b, p
}
