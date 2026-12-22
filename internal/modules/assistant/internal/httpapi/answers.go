// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// CancelAgentAnswer implements api.StrictServerInterface.
func (h *Handlers) CancelAgentAnswer(ctx context.Context, r api.CancelAgentAnswerRequestObject) (api.CancelAgentAnswerResponseObject, error) {
	if err := h.service.CancelAnswer(ctx, uuid.UUID(r.AnswerId)); err != nil {
		return nil, err
	}
	return api.CancelAgentAnswer204Response{}, nil
}

// TakeOverAgentAnswer implements api.StrictServerInterface.
func (h *Handlers) TakeOverAgentAnswer(ctx context.Context, r api.TakeOverAgentAnswerRequestObject) (api.TakeOverAgentAnswerResponseObject, error) {
	handover, err := h.service.TakeOverAnswer(ctx, uuid.UUID(r.AnswerId))
	if err != nil {
		return nil, err
	}
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	return api.TakeOverAgentAnswer200JSONResponse(toHandover(handover, p.UserID)), nil
}

// toHandover is the answer handed over to reader; a receipt's rule and
// destinations only when it is the person the answer is for (docs/explanation/trust-rules.md).
func toHandover(h assistant.Handover, reader uuid.UUID) api.AgentHandover {
	m := h.Answer
	out := api.AgentHandover{
		AnswerId: types.UUID(m.ID), AgentId: types.UUID(m.AuthorID), ChannelId: types.UUID(m.ChannelID), Markdown: m.Markdown,
		Steps: make([]api.AnswerStep, len(m.Answer.Steps)), Files: make([]api.AgentHandoverFile, len(m.Attachments)),
	}
	if m.ThreadRootID != (uuid.UUID{}) {
		out.ThreadRootId = new(types.UUID(m.ThreadRootID))
	}
	for i, s := range m.Answer.Steps {
		out.Steps[i] = api.AnswerStep{At: s.At, Text: optional(s.Text), Tool: optional(s.Tool)}
		switch {
		case s.Rule == (uuid.UUID{}):
		case reader == m.Answer.For:
			out.Steps[i].Rule, out.Steps[i].To = new(types.UUID(s.Rule)), optional(s.To)
		default:
			out.Steps[i].Ruled = new(true)
		}
	}
	for i, f := range m.Attachments {
		out.Files[i] = api.AgentHandoverFile{Id: types.UUID(f.ID), Name: f.Name, ContentType: f.ContentType, Size: f.Size}
	}
	return out
}
