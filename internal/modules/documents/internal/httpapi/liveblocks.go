// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// ListLiveBlocks implements api.DocumentsOperations.
func (h *Handlers) ListLiveBlocks(context.Context, api.ListLiveBlocksRequestObject) (api.ListLiveBlocksResponseObject, error) {
	kinds := h.service.LiveBlocks()
	out := api.ListLiveBlocks200JSONResponse{Items: make([]api.LiveBlock, len(kinds))}
	for i, k := range kinds {
		out.Items[i] = api.LiveBlock{Kind: k.Kind, Operation: k.Operation, Description: k.Description, Params: k.Params, Most: k.Most, On: k.On}
	}
	return out, nil
}
