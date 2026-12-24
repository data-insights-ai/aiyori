// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// GetChannelDocument implements api.DocumentsOperations.
func (h *Handlers) GetChannelDocument(ctx context.Context, r api.GetChannelDocumentRequestObject) (api.GetChannelDocumentResponseObject, error) {
	d, err := h.service.ChannelDocument(ctx, uuid.UUID(r.ChannelId))
	return api.GetChannelDocument200JSONResponse(toDocument(d)), err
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
