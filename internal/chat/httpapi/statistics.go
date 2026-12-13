// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// GetWorkspaceStatistics implements api.StrictServerInterface. The
// statistics count chat's activity, so chat answers them.
func (h *Handlers) GetWorkspaceStatistics(ctx context.Context, r api.GetWorkspaceStatisticsRequestObject) (api.GetWorkspaceStatisticsResponseObject, error) {
	var weeks int
	if r.Params.Weeks != nil {
		weeks = *r.Params.Weeks
	}
	st, err := h.parts.Statistics.Statistics(ctx, weeks)
	if err != nil {
		return nil, err
	}
	out := api.WorkspaceStatistics{TimeZone: st.TimeZone, StoredBytes: st.StoredBytes, Weeks: make([]api.WeekStatistics, len(st.Weeks))}
	for i, w := range st.Weeks {
		out.Weeks[i] = api.WeekStatistics{
			Start: w.Start, Members: w.Members, ActiveMembers: w.Authors, Messages: w.Messages, UploadedBytes: w.UploadedBytes,
		}
	}
	return api.GetWorkspaceStatistics200JSONResponse(out), nil
}
