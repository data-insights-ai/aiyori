// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

// GetChannelDocument implements api.DocumentsOperations.
func (h *Handlers) GetChannelDocument(ctx context.Context, r api.GetChannelDocumentRequestObject) (api.GetChannelDocumentResponseObject, error) {
	d, err := h.service.ChannelDocument(ctx, uuid.UUID(r.ChannelId))
	// None yet is an answer: every reader of a channel asks.
	if errors.Is(err, documents.ErrNotFound) {
		return api.GetChannelDocument200JSONResponse{}, nil
	}
	return api.GetChannelDocument200JSONResponse{Document: new(toDocument(d))}, err
}

// OpenChannelDocument implements api.DocumentsOperations.
func (h *Handlers) OpenChannelDocument(ctx context.Context, r api.OpenChannelDocumentRequestObject) (api.OpenChannelDocumentResponseObject, error) {
	d, err := h.service.OpenChannelDocument(ctx, uuid.UUID(r.ChannelId))
	return api.OpenChannelDocument200JSONResponse(toDocument(d)), err
}

// SetChannelDocument implements api.DocumentsOperations.
func (h *Handlers) SetChannelDocument(ctx context.Context, r api.SetChannelDocumentRequestObject) (api.SetChannelDocumentResponseObject, error) {
	d, err := h.service.SetChannelDocument(ctx, uuid.UUID(r.ChannelId), uuid.UUID(r.Body.DocumentId))
	return api.SetChannelDocument200JSONResponse(toDocument(d)), err
}
