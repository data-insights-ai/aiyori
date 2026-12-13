// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/handbook"
)

// SearchHandbook implements api.StrictServerInterface.
func (h *Handlers) SearchHandbook(ctx context.Context, r api.SearchHandbookRequestObject) (api.SearchHandbookResponseObject, error) {
	res, err := h.handbook.Search(ctx, handbook.Query{Q: r.Params.Q, Limit: maybe.Value(r.Params.Limit)})
	if err != nil {
		return nil, err
	}
	items := make([]api.HandbookSection, len(res.Sections))
	for i, s := range res.Sections {
		items[i] = api.HandbookSection{Page: s.Page, Section: s.Heading, Link: s.Link, Text: s.Text}
	}
	return api.SearchHandbook200JSONResponse{Items: items}, nil
}
