// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat/foreign"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

// EditDocumentBlocks implements api.DocumentsOperations.
func (h *Handlers) EditDocumentBlocks(ctx context.Context, r api.EditDocumentBlocksRequestObject) (api.EditDocumentBlocksResponseObject, error) {
	in := documents.NewEdit{DocumentID: uuid.UUID(r.DocumentId), Ref: uuid.NewV7(), Edits: make([]documents.BlockEdit, len(r.Body.Edits))}
	if r.Body.Ref != nil {
		in.Ref = uuid.UUID(*r.Body.Ref)
	}
	for i, e := range r.Body.Edits {
		in.Edits[i] = documents.BlockEdit{Op: documents.Op(e.Op), Block: maybe.Value(e.Block), Markdown: maybe.Value(e.Markdown)}
	}
	out, err := h.service.Edit(ctx, in)
	if err != nil {
		return nil, err
	}
	return api.EditDocumentBlocks200JSONResponse{
		InEffect: out.InEffect, Rejected: maybe.Of(out.Rejected), Document: toDocument(out.Document),
		EditId: optionalID(out.EditID), ForeignInput: toForeign(out.Foreign),
	}, nil
}

// ListDocumentEdits implements api.DocumentsOperations.
func (h *Handlers) ListDocumentEdits(ctx context.Context, r api.ListDocumentEditsRequestObject) (api.ListDocumentEditsResponseObject, error) {
	version, edits, err := h.service.Edits(ctx, uuid.UUID(r.DocumentId))
	if err != nil {
		return nil, err
	}
	out := api.ListDocumentEdits200JSONResponse{Version: version, Items: make([]api.DocumentEdit, len(edits))}
	for i, e := range edits {
		out.Items[i] = toEdit(e)
	}
	return out, nil
}

// UndoDocumentEdit implements api.DocumentsOperations.
func (h *Handlers) UndoDocumentEdit(ctx context.Context, r api.UndoDocumentEditRequestObject) (api.UndoDocumentEditResponseObject, error) {
	d, err := h.service.Undo(ctx, uuid.UUID(r.DocumentId), uuid.UUID(r.EditId))
	if err != nil {
		return nil, err
	}
	return api.UndoDocumentEdit200JSONResponse(toDocument(d)), nil
}

func toBlocks(blocks []documents.Block) []api.DocumentBlock {
	out := make([]api.DocumentBlock, len(blocks))
	for i, b := range blocks {
		out[i] = api.DocumentBlock{Block: b.Name, Number: b.Number, Type: b.Type, Markdown: b.Markdown}
	}
	return out
}

func toEdit(e documents.EditView) api.DocumentEdit {
	out := api.DocumentEdit{
		Id: types.UUID(e.ID), Suggested: e.Suggested, By: optionalID(e.By), For: optionalID(e.For), AcceptedBy: optionalID(e.AcceptedBy),
		CreatedAt: e.At, ForeignInput: toForeign(e.Foreign),
		Digest:  optionalText(e.Digest),
		Changes: make([]api.DocumentEditChange, len(e.Changes)), Written: make([]api.DocumentEditRange, len(e.Written)),
	}
	for i, c := range e.Changes {
		out.Changes[i] = api.DocumentEditChange{Range: toRange(c.Range), Before: optionalText(c.Before), After: optionalText(c.After), Below: c.Below, Gone: c.Gone}
	}
	for i, w := range e.Written {
		out.Written[i] = toRange(w)
	}
	return out
}

// toRange is where a change stands; one whose blocks are gone may have lost
// its place.
func toRange(r documents.Range) api.DocumentEditRange {
	return api.DocumentEditRange{From: max(0, r.From), To: max(0, r.To)}
}

func toForeign(found []foreign.Found) *api.DocumentForeignInputs {
	if len(found) == 0 {
		return nil
	}
	out := make(api.DocumentForeignInputs, len(found))
	for i, f := range found {
		out[i] = api.DocumentForeignInput{Value: f.Value, From: make([]api.DocumentInputOrigin, len(f.From))}
		for j, o := range f.From {
			out[i].From[j].Kind = api.DocumentInputOriginKind(o.Kind)
			if id, err := uuid.Parse(o.ID); err == nil {
				out[i].From[j].MessageId = optionalID(id)
			}
		}
	}
	return &out
}

func optionalText(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
