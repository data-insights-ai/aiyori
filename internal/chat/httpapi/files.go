// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
)

// ListChannelFiles implements api.StrictServerInterface.
func (h *Handlers) ListChannelFiles(ctx context.Context, r api.ListChannelFilesRequestObject) (api.ListChannelFilesResponseObject, error) {
	q := files.FileQuery{Limit: limit(r.Params.Limit)}
	if r.Params.Cursor != nil {
		q.Cursor = *r.Params.Cursor
	}
	if r.Params.Type != nil {
		q.Kind = files.FileKind(*r.Params.Type)
	}
	if r.Params.Q != nil {
		q.Text = *r.Params.Q
	}
	if r.Params.Sort != nil {
		q.Sort = files.FileSort(*r.Params.Sort)
	}
	page, err := h.parts.Files.Files(ctx, uuid.UUID(r.ChannelId), q)
	if err != nil {
		return nil, err
	}
	items := make([]api.ChannelFile, len(page.Items))
	for i, a := range page.Items {
		items[i] = api.ChannelFile{Attachment: toAttachment(a), UploaderId: types.UUID(a.UploaderID)}
	}
	return api.ListChannelFiles200JSONResponse{Items: items, NextCursor: keyCursor(page.Next)}, nil
}
