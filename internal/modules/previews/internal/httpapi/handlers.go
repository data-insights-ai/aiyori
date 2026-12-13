// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the previews module's operation (removing a
// link's preview from a message) and declares its personal data. Its
// errors are chat's, which chat's status mapping answers.
package httpapi

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/previews"
)

// Handlers implements api.PreviewsOperations.
type Handlers struct {
	service *previews.Service
}

// NewHandlers answers with service.
func NewHandlers(service *previews.Service) *Handlers { return &Handlers{service: service} }

// RemoveLinkPreview implements api.PreviewsOperations.
func (h *Handlers) RemoveLinkPreview(ctx context.Context, r api.RemoveLinkPreviewRequestObject) (api.RemoveLinkPreviewResponseObject, error) {
	if err := h.service.Remove(ctx, uuid.UUID(r.MessageId), r.Position); err != nil {
		return nil, err
	}
	return api.RemoveLinkPreview204Response{}, nil
}

// Personal declares that the module keeps nothing about a person.
var Personal = module.Personal{
	None: "a preview is what a linked page says of itself, keyed by the message; who posted the link is chat's, " +
		"and the previews go with the message's text (deleted, erased or expired with it)",
}
