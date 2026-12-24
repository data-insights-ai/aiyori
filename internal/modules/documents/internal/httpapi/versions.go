// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"strconv"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// ListDocumentVersions implements api.DocumentsOperations.
func (h *Handlers) ListDocumentVersions(
	ctx context.Context, r api.ListDocumentVersionsRequestObject,
) (api.ListDocumentVersionsResponseObject, error) {
	before := 0
	if r.Params.Cursor != nil {
		v, err := strconv.ParseInt(*r.Params.Cursor, 10, 32)
		if err != nil || v < 1 {
			return nil, paging.InvalidCursor(documents.ErrInvalidInput)
		}
		before = int(v)
	}
	list, more, err := h.service.Versions(ctx, uuid.UUID(r.DocumentId), before, maybe.Value(r.Params.Limit))
	if err != nil {
		return nil, err
	}
	out := api.ListDocumentVersions200JSONResponse{Items: make([]api.DocumentVersion, len(list))}
	for i, v := range list {
		out.Items[i] = toVersion(v)
	}
	if more {
		out.NextCursor = new(strconv.Itoa(list[len(list)-1].Version))
	}
	return out, nil
}

// GetDocumentVersion implements api.DocumentsOperations.
func (h *Handlers) GetDocumentVersion(ctx context.Context, r api.GetDocumentVersionRequestObject) (api.GetDocumentVersionResponseObject, error) {
	t, err := h.service.VersionOf(ctx, uuid.UUID(r.DocumentId), r.Version)
	if err != nil {
		return nil, err
	}
	v := toVersion(t.Version)
	out := api.GetDocumentVersion200JSONResponse{Version: v.Version, Authors: v.Authors, CreatedAt: v.CreatedAt, Schema: documents.SchemaVersion}
	if maybe.Value(r.Params.Format) == api.GetDocumentVersionParamsFormatMarkdown {
		out.Markdown = new(h.service.Markdown(t.Tree))
		return out, nil
	}
	out.Content, err = treeOf(t.Tree)
	return out, err
}

// RestoreDocumentVersion implements api.DocumentsOperations.
func (h *Handlers) RestoreDocumentVersion(
	ctx context.Context, r api.RestoreDocumentVersionRequestObject,
) (api.RestoreDocumentVersionResponseObject, error) {
	d, err := h.service.Restore(ctx, uuid.UUID(r.DocumentId), r.Version)
	if err != nil {
		return nil, err
	}
	return api.RestoreDocumentVersion200JSONResponse(toDocument(d)), nil
}

func toVersion(v documents.Version) api.DocumentVersion {
	out := api.DocumentVersion{Version: v.Version, Authors: make([]types.UUID, len(v.Authors)), CreatedAt: v.At}
	for i, a := range v.Authors {
		out.Authors[i] = types.UUID(a)
	}
	return out
}

// treeOf is a text as the editor's tree.
func treeOf(tree interface{ JSON() ([]byte, error) }) (*map[string]any, error) {
	raw, err := tree.JSON()
	if err != nil {
		return nil, fmt.Errorf("write the document: %w", err)
	}
	var content map[string]any
	if err := json.Unmarshal(raw, &content); err != nil {
		return nil, fmt.Errorf("write the document: %w", err)
	}
	return &content, nil
}
