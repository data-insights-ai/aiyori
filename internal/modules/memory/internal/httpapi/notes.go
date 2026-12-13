// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// ListAssistantNotes implements api.StrictServerInterface.
func (h *Handlers) ListAssistantNotes(ctx context.Context, r api.ListAssistantNotesRequestObject) (api.ListAssistantNotesResponseObject, error) {
	notes, err := h.notes.Notes(ctx, uuid.UUID(r.AssistantId))
	if err != nil {
		return nil, err
	}
	out := api.ListAssistantNotes200JSONResponse{Items: make([]api.AssistantNote, len(notes))}
	for i, n := range notes {
		out.Items[i] = toNote(n)
	}
	return out, nil
}

// CreateAssistantNote implements api.StrictServerInterface.
func (h *Handlers) CreateAssistantNote(ctx context.Context, r api.CreateAssistantNoteRequestObject) (api.CreateAssistantNoteResponseObject, error) {
	n, err := h.notes.AddNote(ctx, uuid.UUID(r.AssistantId), r.Body.Text)
	if err != nil {
		return nil, err
	}
	return api.CreateAssistantNote201JSONResponse(toNote(n)), nil
}

// UpdateAssistantNote implements api.StrictServerInterface.
func (h *Handlers) UpdateAssistantNote(ctx context.Context, r api.UpdateAssistantNoteRequestObject) (api.UpdateAssistantNoteResponseObject, error) {
	n, err := h.notes.UpdateNote(ctx, uuid.UUID(r.NoteId), r.Body.Text)
	if err != nil {
		return nil, err
	}
	return api.UpdateAssistantNote200JSONResponse(toNote(n)), nil
}

// DeleteAssistantNote implements api.StrictServerInterface.
func (h *Handlers) DeleteAssistantNote(ctx context.Context, r api.DeleteAssistantNoteRequestObject) (api.DeleteAssistantNoteResponseObject, error) {
	if err := h.notes.DeleteNote(ctx, uuid.UUID(r.NoteId)); err != nil {
		return nil, err
	}
	return api.DeleteAssistantNote204Response{}, nil
}

func toNote(n memory.Note) api.AssistantNote {
	return api.AssistantNote{Id: types.UUID(n.ID), AssistantId: types.UUID(n.AssistantID), Text: n.Text, CreatedAt: n.CreatedAt, UpdatedAt: n.UpdatedAt}
}
