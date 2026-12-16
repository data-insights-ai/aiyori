// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// ListNotifications implements api.StrictServerInterface.
func (h *Handlers) ListNotifications(ctx context.Context, req api.ListNotificationsRequestObject) (api.ListNotificationsResponseObject, error) {
	before, err := paging.Cursor(req.Params.Cursor, notify.ErrInvalidInput)
	if err != nil {
		return nil, err
	}
	limit, unread := 0, false
	if req.Params.Limit != nil {
		limit = *req.Params.Limit
	}
	if req.Params.Unread != nil {
		unread = *req.Params.Unread
	}
	list, err := h.parts.Inbox.Notifications(ctx, before, unread, limit)
	if err != nil {
		return nil, err
	}
	out := api.ListNotifications200JSONResponse{Items: toNotifications(list.Items), UnreadCount: list.Unread}
	if list.Next != (uuid.UUID{}) {
		out.NextCursor = new(list.Next.String())
	}
	return out, nil
}

// MarkNotificationRead implements api.StrictServerInterface.
func (h *Handlers) MarkNotificationRead(ctx context.Context, req api.MarkNotificationReadRequestObject) (api.MarkNotificationReadResponseObject, error) {
	if err := h.parts.Inbox.MarkRead(ctx, uuid.UUID(req.NotificationId)); err != nil {
		return nil, err
	}
	return api.MarkNotificationRead204Response{}, nil
}

// MarkNotificationsRead implements api.StrictServerInterface.
func (h *Handlers) MarkNotificationsRead(ctx context.Context, req api.MarkNotificationsReadRequestObject) (api.MarkNotificationsReadResponseObject, error) {
	f := notify.Filter{ChannelID: uuid.UUID(maybe.Value(req.Body.ChannelId)), ThreadRootID: uuid.UUID(maybe.Value(req.Body.ThreadRootId))}
	if err := h.parts.Inbox.MarkAllRead(ctx, f); err != nil {
		return nil, err
	}
	return api.MarkNotificationsRead204Response{}, nil
}

// GetInbox implements api.StrictServerInterface.
func (h *Handlers) GetInbox(ctx context.Context, _ api.GetInboxRequestObject) (api.GetInboxResponseObject, error) {
	in, err := h.parts.Inbox.Inbox(ctx)
	if err != nil {
		return nil, err
	}
	threads := make([]api.InboxThread, len(in.Threads))
	for i, t := range in.Threads {
		threads[i] = api.InboxThread{
			ChannelId: types.UUID(t.ChannelID), ThreadRootId: types.UUID(t.ThreadRootID), LastReplyAt: t.LastReplyAt,
			UnreadReplies: t.Unread,
		}
	}
	return api.GetInbox200JSONResponse{
		Channels: toConversations(in.Channels), DirectMessages: toConversations(in.Direct), Threads: threads,
		Mentions: toNotifications(in.Mentions), Notifications: toNotifications(in.Notifications), Reactions: toNotifications(in.Reactions),
	}, nil
}

func toConversations(in []notify.Conversation) []api.InboxConversation {
	out := make([]api.InboxConversation, len(in))
	for i, c := range in {
		out[i] = api.InboxConversation{ChannelId: types.UUID(c.ChannelID), LastMessageAt: c.LastMessageAt}
		if c.Unread > 0 {
			out[i].UnreadCount = new(c.Unread)
		}
	}
	return out
}
