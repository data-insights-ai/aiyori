// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// ListAgentNotes implements api.StrictServerInterface.
func (h *Handlers) ListAgentNotes(ctx context.Context, r api.ListAgentNotesRequestObject) (api.ListAgentNotesResponseObject, error) {
	notes, err := h.notes.Notes(ctx, uuid.UUID(r.AgentId))
	if err != nil {
		return nil, h.hosted(ctx, r.AgentId, err)
	}
	out := api.ListAgentNotes200JSONResponse{Items: make([]api.AssistantNote, len(notes))}
	for i, n := range notes {
		out.Items[i] = toNote(n)
	}
	return out, nil
}

// CreateAgentNote implements api.StrictServerInterface.
func (h *Handlers) CreateAgentNote(ctx context.Context, r api.CreateAgentNoteRequestObject) (api.CreateAgentNoteResponseObject, error) {
	n, err := h.notes.AddNote(ctx, uuid.UUID(r.AgentId), r.Body.Text)
	if err != nil {
		return nil, h.hosted(ctx, r.AgentId, err)
	}
	return api.CreateAgentNote201JSONResponse(toNote(n)), nil
}

// UpdateAgentNote implements api.StrictServerInterface.
func (h *Handlers) UpdateAgentNote(ctx context.Context, r api.UpdateAgentNoteRequestObject) (api.UpdateAgentNoteResponseObject, error) {
	n, err := h.notes.UpdateNote(ctx, uuid.UUID(r.NoteId), r.Body.Text)
	if err != nil {
		return nil, err
	}
	return api.UpdateAgentNote200JSONResponse(toNote(n)), nil
}

// DeleteAgentNote implements api.StrictServerInterface.
func (h *Handlers) DeleteAgentNote(ctx context.Context, r api.DeleteAgentNoteRequestObject) (api.DeleteAgentNoteResponseObject, error) {
	if err := h.notes.DeleteNote(ctx, uuid.UUID(r.NoteId)); err != nil {
		return nil, err
	}
	return api.DeleteAgentNote204Response{}, nil
}

func toNote(n memory.Note) api.AssistantNote {
	return api.AssistantNote{Id: types.UUID(n.ID), AssistantId: types.UUID(n.AssistantID), Text: n.Text, CreatedAt: n.CreatedAt, UpdatedAt: n.UpdatedAt}
}
