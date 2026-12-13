// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/calls"
)

// CreateMeetingCall implements api.StrictServerInterface.
func (h *Handlers) CreateMeetingCall(ctx context.Context, r api.CreateMeetingCallRequestObject) (api.CreateMeetingCallResponseObject, error) {
	posted, err := h.calls.CreateCall(ctx, uuid.UUID(r.ChannelId), calls.CallInput{
		Tool: meetings.Tool(maybe.Value(r.Body.Tool)), Title: maybe.Value(r.Body.Title), ThreadRootID: uuid.UUID(maybe.Value(r.Body.ThreadRootId)),
	})
	if err != nil {
		return nil, err
	}
	return api.CreateMeetingCall201JSONResponse(toCall(posted)), nil
}

func toCall(p calls.Posted) api.MeetingCall {
	return api.MeetingCall{
		Tool: api.MeetingToolName(p.Call.Tool), JoinUrl: p.Call.URL, Code: maybe.Of(p.Call.Code), Title: maybe.Of(p.Call.Title),
		ChannelId: types.UUID(p.Message.ChannelID), MessageId: types.UUID(p.Message.ID), StartedAt: p.Call.Start.UTC(),
	}
}
