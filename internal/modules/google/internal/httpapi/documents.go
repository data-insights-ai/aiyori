// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"encoding/json/v2"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/documents"
)

// ReadDocument implements api.StrictServerInterface: the structure as the
// assistant's tools read it (documents.Shown), in the contract's shape.
func (h *Handlers) ReadDocument(ctx context.Context, r api.ReadDocumentRequestObject) (api.ReadDocumentResponseObject, error) {
	w, err := google.WriterFrom(ctx)
	if err != nil {
		return nil, err
	}
	var ranges []string
	if r.Params.Range != nil {
		ranges = *r.Params.Range
	}
	f, err := h.documents.ReadOf(ctx, w.PersonID, maybe.Value(r.Params.Account), documents.Kind(r.Params.Kind), r.FileId, ranges)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(documents.Shown(f))
	if err != nil {
		return nil, err
	}
	var out api.DocumentStructure
	err = json.Unmarshal(b, &out)
	return api.ReadDocument200JSONResponse(out), err
}

// EditDocument implements api.StrictServerInterface.
func (h *Handlers) EditDocument(ctx context.Context, r api.EditDocumentRequestObject) (api.EditDocumentResponseObject, error) {
	w, err := google.WriterFrom(ctx)
	if err != nil {
		return nil, err
	}
	edits, err := json.Marshal(r.Body.Edits)
	if err != nil {
		return nil, err
	}
	e, err := documents.EditOf(documents.Kind(r.Body.Kind), maybe.Value(r.Body.Account), r.FileId, edits)
	if err != nil {
		return nil, err
	}
	e.Formulas = maybe.Value(r.Body.Formulas) && e.Kind == documents.KindSpreadsheet
	done, err := h.documents.Edit(ctx, w, e)
	if err != nil {
		return nil, err
	}
	return api.EditDocument200JSONResponse{Account: done.Account, Link: done.Link, Edits: done.Edits}, nil
}
