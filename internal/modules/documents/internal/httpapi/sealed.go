// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"strconv"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// CreateSealedDocument implements api.DocumentsOperations.
func (h *Handlers) CreateSealedDocument(
	ctx context.Context, r api.CreateSealedDocumentRequestObject,
) (api.CreateSealedDocumentResponseObject, error) {
	b := r.Body
	d, err := h.service.CreateSealed(ctx, uuid.UUID(r.ChannelId), documents.NewSealed{
		DocumentID: uuid.UUID(b.DocumentId), MessageID: uuid.UUID(b.MessageId), Ciphertext: b.Ciphertext, Epoch: b.Epoch,
		Schema: b.Schema, Ref: uuid.UUID(b.Ref), Snapshot: b.Snapshot,
	})
	if err != nil {
		return nil, err
	}
	out, err := h.toText(documents.Text{Document: d}, api.GetDocumentParamsFormatJson)
	return api.CreateSealedDocument201JSONResponse(out), err
}

// ListSealedDocumentEntries implements api.DocumentsOperations.
func (h *Handlers) ListSealedDocumentEntries(
	ctx context.Context, r api.ListSealedDocumentEntriesRequestObject,
) (api.ListSealedDocumentEntriesResponseObject, error) {
	after := r.Params.After
	if r.Params.Cursor != nil {
		v, err := strconv.ParseInt(*r.Params.Cursor, 10, 32)
		if err != nil {
			return nil, paging.InvalidCursor(documents.ErrInvalidInput)
		}
		after = int(v)
	}
	entries, more, err := h.service.Sealed(ctx, uuid.UUID(r.DocumentId), after, paging.Limit(maybe.Value(r.Params.Limit)))
	if err != nil {
		return nil, err
	}
	out := api.ListSealedDocumentEntries200JSONResponse{Items: toEntries(entries)}
	if more {
		out.NextCursor = new(strconv.Itoa(entries[len(entries)-1].Version))
	}
	return out, nil
}

// SendSealedDocumentEntry implements api.DocumentsOperations.
func (h *Handlers) SendSealedDocumentEntry(
	ctx context.Context, r api.SendSealedDocumentEntryRequestObject,
) (api.SendSealedDocumentEntryResponseObject, error) {
	b := r.Body
	e, err := h.service.SendSealed(ctx, uuid.UUID(r.DocumentId), documents.NewEntry{
		Kind: documents.EntryKind(b.Kind), Version: b.Version, Ref: uuid.UUID(b.Ref), Schema: b.Schema, Epoch: b.Epoch, Sealed: b.Sealed,
	})
	if err != nil {
		return nil, err
	}
	return api.SendSealedDocumentEntry200JSONResponse(toEntry(e)), nil
}

// ListSealedDocumentObjections implements api.DocumentsOperations.
func (h *Handlers) ListSealedDocumentObjections(
	ctx context.Context, r api.ListSealedDocumentObjectionsRequestObject,
) (api.ListSealedDocumentObjectionsResponseObject, error) {
	after, err := paging.Cursor(r.Params.Cursor, documents.ErrInvalidInput)
	if err != nil {
		return nil, err
	}
	entries, more, err := h.service.Objections(ctx, uuid.UUID(r.DocumentId), r.Params.Version, after)
	if err != nil {
		return nil, err
	}
	out := api.ListSealedDocumentObjections200JSONResponse{Items: toEntries(entries)}
	if more {
		out.NextCursor = new(entries[len(entries)-1].Ref.String())
	}
	return out, nil
}

func toSealing(at *documents.Sealing) *api.DocumentSealing {
	if at == nil {
		return nil
	}
	return &api.DocumentSealing{Snapshot: at.Snapshot, Contested: at.Contested, Due: at.Due}
}

func toEntry(e documents.Entry) api.SealedDocumentEntry {
	return api.SealedDocumentEntry{
		Version: e.Version, Kind: api.SealedEntryKind(e.Kind), Ref: types.UUID(e.Ref), By: optionalID(e.By), Sealed: e.Sealed, CreatedAt: e.At,
	}
}

func toEntries(entries []documents.Entry) []api.SealedDocumentEntry {
	out := make([]api.SealedDocumentEntry, len(entries))
	for i, e := range entries {
		out[i] = toEntry(e)
	}
	return out
}

func toSealedAuthorship(e documents.Entry) api.SealedDocumentAuthorship {
	return api.SealedDocumentAuthorship{
		DocumentId: types.UUID(e.DocumentID), Version: e.Version, Kind: api.SealedEntryKind(e.Kind), Ref: types.UUID(e.Ref),
		By: optionalID(e.By), Sealed: e.Sealed, CreatedAt: e.At,
	}
}
