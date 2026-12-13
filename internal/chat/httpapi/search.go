// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
)

// SearchMessages implements api.StrictServerInterface.
func (h *Handlers) SearchMessages(ctx context.Context, r api.SearchMessagesRequestObject) (api.SearchMessagesResponseObject, error) {
	var cursor string
	if r.Params.Cursor != nil {
		cursor = *r.Params.Cursor
	}
	var order search.Order
	if r.Params.Sort != nil {
		order = search.Order(*r.Params.Sort)
	}
	page, err := h.parts.Search.Search(ctx, r.Params.Q, order, cursor, limit(r.Params.Limit))
	if err != nil {
		return nil, err
	}
	out := api.SearchMessages200JSONResponse{
		Items: make([]api.SearchResult, len(page.Items)), Channels: make([]api.Channel, len(page.Channels)),
	}
	for i, res := range page.Items {
		out.Items[i] = api.SearchResult{Message: ToMessage(ctx, res.MessageView), Rank: res.Rank, Snippet: toSnippet(res.Snippet)}
	}
	for i, c := range page.Channels {
		out.Channels[i] = toChannel(c)
	}
	if page.Next != "" {
		out.NextCursor = &page.Next
	}
	return out, nil
}

func toSnippet(parts []search.SnippetPart) []api.SnippetPart {
	out := make([]api.SnippetPart, len(parts))
	for i, p := range parts {
		out[i] = api.SnippetPart{Text: p.Text, Match: p.Match}
	}
	return out
}
