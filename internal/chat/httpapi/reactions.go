// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/reading"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// AddReaction implements api.StrictServerInterface.
func (h *Handlers) AddReaction(ctx context.Context, r api.AddReactionRequestObject) (api.AddReactionResponseObject, error) {
	if err := h.parts.Reactions.React(ctx, uuid.UUID(r.MessageId), r.Emoji); err != nil {
		return nil, err
	}
	return api.AddReaction204Response{}, nil
}

// RemoveReaction implements api.StrictServerInterface.
func (h *Handlers) RemoveReaction(ctx context.Context, r api.RemoveReactionRequestObject) (api.RemoveReactionResponseObject, error) {
	if err := h.parts.Reactions.Unreact(ctx, uuid.UUID(r.MessageId), r.Emoji); err != nil {
		return nil, err
	}
	return api.RemoveReaction204Response{}, nil
}

// MarkThreadRead implements api.StrictServerInterface.
func (h *Handlers) MarkThreadRead(ctx context.Context, r api.MarkThreadReadRequestObject) (api.MarkThreadReadResponseObject, error) {
	if err := h.parts.Reading.MarkThreadRead(ctx, uuid.UUID(r.MessageId), uuid.UUID(r.Body.MessageId)); err != nil {
		return nil, err
	}
	return api.MarkThreadRead204Response{}, nil
}

// MarkAllThreadsRead implements api.StrictServerInterface.
func (h *Handlers) MarkAllThreadsRead(ctx context.Context, _ api.MarkAllThreadsReadRequestObject) (api.MarkAllThreadsReadResponseObject, error) {
	if err := h.parts.Reading.MarkAllThreadsRead(ctx); err != nil {
		return nil, err
	}
	return api.MarkAllThreadsRead204Response{}, nil
}

// ListMyThreads implements api.StrictServerInterface.
func (h *Handlers) ListMyThreads(ctx context.Context, r api.ListMyThreadsRequestObject) (api.ListMyThreadsResponseObject, error) {
	if r.Params.Root != nil {
		roots := make([]uuid.UUID, len(*r.Params.Root))
		for i, id := range *r.Params.Root {
			roots[i] = uuid.UUID(id)
		}
		named, err := h.parts.Reading.ThreadsByRoot(ctx, roots)
		if err != nil {
			return nil, err
		}
		return api.ListMyThreads200JSONResponse{Items: followedThreads(ctx, named)}, nil
	}
	before, err := paging.Cursor(r.Params.Cursor, chat.ErrInvalidInput)
	if err != nil {
		return nil, err
	}
	page, err := h.parts.Reading.MyThreads(ctx, before, limit(r.Params.Limit), r.Params.Unread != nil && *r.Params.Unread)
	if err != nil {
		return nil, err
	}
	return api.ListMyThreads200JSONResponse{Items: followedThreads(ctx, page.Items), NextCursor: nextCursor(page.Next)}, nil
}

func followedThreads(ctx context.Context, in []reading.FollowedThreadView) []api.FollowedThread {
	out := make([]api.FollowedThread, len(in))
	for i, t := range in {
		out[i] = api.FollowedThread{Root: ToMessage(ctx, t.Root), LastReplyId: types.UUID(t.LastReplyID), UnreadCount: t.Unread, Seq: t.Seq}
	}
	return out
}

func toReactions(in []chat.ReactionSummary) []api.Reaction {
	out := make([]api.Reaction, len(in))
	for i, r := range in {
		users := make([]types.UUID, len(r.UserIDs))
		for j, id := range r.UserIDs {
			users[j] = types.UUID(id)
		}
		out[i] = api.Reaction{Emoji: r.Emoji, Count: len(users), UserIds: users, Reacted: r.Reacted}
	}
	return out
}

// FollowThread implements api.StrictServerInterface.
func (h *Handlers) FollowThread(ctx context.Context, r api.FollowThreadRequestObject) (api.FollowThreadResponseObject, error) {
	if err := h.parts.Reading.SetFollowing(ctx, uuid.UUID(r.MessageId), true); err != nil {
		return nil, err
	}
	return api.FollowThread204Response{}, nil
}

// UnfollowThread implements api.StrictServerInterface.
func (h *Handlers) UnfollowThread(ctx context.Context, r api.UnfollowThreadRequestObject) (api.UnfollowThreadResponseObject, error) {
	if err := h.parts.Reading.SetFollowing(ctx, uuid.UUID(r.MessageId), false); err != nil {
		return nil, err
	}
	return api.UnfollowThread204Response{}, nil
}
