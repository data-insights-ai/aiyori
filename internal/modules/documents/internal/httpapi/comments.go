// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

// ListDocumentComments implements api.DocumentsOperations.
func (h *Handlers) ListDocumentComments(
	ctx context.Context, r api.ListDocumentCommentsRequestObject,
) (api.ListDocumentCommentsResponseObject, error) {
	version, list, err := h.service.Comments(ctx, uuid.UUID(r.DocumentId))
	if err != nil {
		return nil, err
	}
	out := api.ListDocumentComments200JSONResponse{Version: version, Items: make([]api.DocumentComment, len(list))}
	for i, c := range list {
		out.Items[i] = toComment(c)
	}
	return out, nil
}

// CommentOnDocument implements api.DocumentsOperations.
func (h *Handlers) CommentOnDocument(ctx context.Context, r api.CommentOnDocumentRequestObject) (api.CommentOnDocumentResponseObject, error) {
	c, err := h.service.Comment(ctx, uuid.UUID(r.DocumentId), documents.NewComment{
		Markdown: r.Body.Markdown, Version: r.Body.Version, Range: documents.Range{From: r.Body.Range.From, To: r.Body.Range.To},
	})
	if err != nil {
		return nil, err
	}
	return api.CommentOnDocument201JSONResponse(toComment(c)), nil
}

func toComment(c documents.CommentView) api.DocumentComment {
	out := api.DocumentComment{MessageId: types.UUID(c.MessageID), Version: c.Version, By: optionalID(c.By), CreatedAt: c.At}
	if c.Words != "" {
		out.Range, out.Quote = &api.DocumentRange{From: c.Range.From, To: c.Range.To}, new(c.Words)
	}
	return out
}
