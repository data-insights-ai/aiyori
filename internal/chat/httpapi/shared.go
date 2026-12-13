// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// ListSharedChannels implements api.StrictServerInterface.
func (h *Handlers) ListSharedChannels(ctx context.Context, r api.ListSharedChannelsRequestObject) (api.ListSharedChannelsResponseObject, error) {
	after, err := paging.Cursor(r.Params.Cursor, chat.ErrInvalidInput)
	if err != nil {
		return nil, err
	}
	page, err := h.parts.Channels.SharedChannels(ctx, uuid.UUID(r.UserId), after, limit(r.Params.Limit))
	if err != nil {
		return nil, err
	}
	return api.ListSharedChannels200JSONResponse(channelList(page)), nil
}

// channelList is a page of channels the caller sees without its role.
func channelList(page chat.Page[chat.Channel]) api.ChannelList {
	items := make([]api.Channel, len(page.Items))
	for i, c := range page.Items {
		items[i] = toChannel(chat.ChannelView{Channel: c})
	}
	return api.ChannelList{Items: items, NextCursor: nextCursor(page.Next)}
}
