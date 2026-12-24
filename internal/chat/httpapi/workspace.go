// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// SearchWorkspace implements api.StrictServerInterface.
func (h *Handlers) SearchWorkspace(ctx context.Context, r api.SearchWorkspaceRequestObject) (api.SearchWorkspaceResponseObject, error) {
	limit := 0
	if r.Params.Limit != nil {
		limit = *r.Params.Limit
	}
	page, err := h.parts.Search.SearchByMeaning(ctx, r.Params.Q, limit)
	if err != nil {
		return nil, err
	}
	out := api.SearchWorkspace200JSONResponse{
		Items: make([]api.SearchResult, len(page.Items)), Channels: make([]api.Channel, len(page.Channels)), ByMeaning: page.ByMeaning,
	}
	for i, res := range page.Items {
		out.Items[i] = api.SearchResult{Message: ToMessage(ctx, res.MessageView), Rank: res.Rank, Snippet: toSnippet(res.Snippet)}
	}
	for i, c := range page.Channels {
		out.Channels[i] = toChannel(c)
	}
	out.Texts = toTexts(page.Texts)
	if page.Problem != "" {
		out.Problem = new(api.WorkspaceSearchProblem(page.Problem))
	}
	return out, nil
}
