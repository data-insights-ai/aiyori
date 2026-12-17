// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// ListMyChannels implements api.StrictServerInterface.
func (h *Handlers) ListMyChannels(ctx context.Context, r api.ListMyChannelsRequestObject) (api.ListMyChannelsResponseObject, error) {
	if r.Params.Id != nil {
		ids := make([]uuid.UUID, len(*r.Params.Id))
		for i, id := range *r.Params.Id {
			ids[i] = uuid.UUID(id)
		}
		named, err := h.parts.Channels.MyChannelsByID(ctx, ids)
		if err != nil {
			return nil, err
		}
		return api.ListMyChannels200JSONResponse{Items: myEntries(named)}, nil
	}
	after, err := paging.Cursor(r.Params.Cursor, chat.ErrInvalidInput)
	if err != nil {
		return nil, err
	}
	var readableBy *uuid.UUID
	if r.Params.ReadableBy != nil {
		readableBy = new(uuid.UUID(*r.Params.ReadableBy))
	}
	page, err := h.parts.Channels.MyChannels(ctx, after, limit(r.Params.Limit), readableBy)
	if err != nil {
		return nil, err
	}
	return api.ListMyChannels200JSONResponse{Items: myEntries(page.Items), NextCursor: nextCursor(page.Next)}, nil
}

// myEntries are conversations as the caller's list shows them.
func myEntries(views []chat.ChannelView) []api.Channel {
	items := make([]api.Channel, len(views))
	for i, c := range views {
		items[i] = toChannel(c)
		items[i].Unread = new(c.Unread)
		items[i].Head = new(toHead(c.Head))
		if c.Kind == chat.KindDirect {
			items[i].UnreadCount = new(c.UnreadCount)
		}
		items[i].LastActivityAt = new(c.LastActivityAt)
		items[i].MentionCount = new(c.Mentions)
		items[i].BroadcastCount = new(c.Broadcasts)
	}
	return items
}

// ListChannelDirectory implements api.StrictServerInterface.
func (h *Handlers) ListChannelDirectory(ctx context.Context, r api.ListChannelDirectoryRequestObject) (api.ListChannelDirectoryResponseObject, error) {
	q := channels.DirectoryQuery{Limit: limit(r.Params.Limit)}
	if r.Params.Cursor != nil {
		q.Cursor = *r.Params.Cursor
	}
	if r.Params.Q != nil {
		q.Text = *r.Params.Q
	}
	if r.Params.Sort != nil {
		q.Sort = channels.DirectorySort(*r.Params.Sort)
	}
	if r.Params.Type != nil {
		q.Type = channels.DirectoryType(*r.Params.Type)
	}
	if r.Params.Show != nil {
		q.Show = channels.DirectoryShow(*r.Params.Show)
	}
	if r.Params.Label != nil {
		q.Label = uuid.UUID(*r.Params.Label)
	}
	page, err := h.parts.Channels.Directory(ctx, q)
	if err != nil {
		return nil, err
	}
	items := make([]api.Channel, len(page.Items))
	for i, c := range page.Items {
		items[i] = toChannel(c.ChannelView)
		items[i].MemberCount = new(c.Members)
	}
	return api.ListChannelDirectory200JSONResponse{Items: items, NextCursor: keyCursor(page.Next)}, nil
}

// CreateChannel implements api.StrictServerInterface.
func (h *Handlers) CreateChannel(ctx context.Context, r api.CreateChannelRequestObject) (api.CreateChannelResponseObject, error) {
	req := channels.NewChannel{Name: r.Body.Name, Kind: chat.Kind(r.Body.Kind), Encrypted: r.Body.Encrypted != nil && *r.Body.Encrypted}
	if r.Body.Topic != nil {
		req.Topic = *r.Body.Topic
	}
	c, err := h.parts.Channels.CreateChannel(ctx, req)
	if err != nil {
		return nil, err
	}
	return api.CreateChannel201JSONResponse(toChannel(c)), nil
}

// OpenDirectChannel implements api.StrictServerInterface.
func (h *Handlers) OpenDirectChannel(ctx context.Context, r api.OpenDirectChannelRequestObject) (api.OpenDirectChannelResponseObject, error) {
	c, err := h.parts.Channels.OpenDirect(ctx, ids(r.Body.UserIds))
	if err != nil {
		return nil, err
	}
	return api.OpenDirectChannel200JSONResponse(toChannel(c)), nil
}

// GetChannel implements api.StrictServerInterface.
func (h *Handlers) GetChannel(ctx context.Context, r api.GetChannelRequestObject) (api.GetChannelResponseObject, error) {
	c, err := h.service.Channel(ctx, uuid.UUID(r.ChannelId))
	if err != nil {
		return nil, err
	}
	out := toChannel(c)
	out.MayNotifyAll = new(c.NotifyAll)
	out.MayPost = new(c.MayPost)
	return api.GetChannel200JSONResponse(out), nil
}

// GetChannels implements api.StrictServerInterface.
func (h *Handlers) GetChannels(ctx context.Context, r api.GetChannelsRequestObject) (api.GetChannelsResponseObject, error) {
	ids := make([]uuid.UUID, len(r.Params.Id))
	for i, id := range r.Params.Id {
		ids[i] = uuid.UUID(id)
	}
	channels, err := h.parts.Channels.Channels(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := api.GetChannels200JSONResponse{Items: make([]api.Channel, len(channels))}
	for i, c := range channels {
		out.Items[i] = toChannel(c)
	}
	return out, nil
}

// UpdateChannel implements api.StrictServerInterface.
func (h *Handlers) UpdateChannel(ctx context.Context, r api.UpdateChannelRequestObject) (api.UpdateChannelResponseObject, error) {
	change := channels.ChannelChange{
		Name: r.Body.Name, Topic: r.Body.Topic, Description: r.Body.Description, Archived: r.Body.Archived, Default: r.Body.IsDefault,
	}
	if r.Body.Kind != nil {
		change.Kind = new(chat.Kind(*r.Body.Kind))
	}
	if r.Body.PostingMode != nil {
		change.PostingMode = new(chat.PostingMode(*r.Body.PostingMode))
	}
	change.ReaderReactions, change.ReaderReplies, change.LinkPreviews = r.Body.ReaderReactions, r.Body.ReaderReplies, r.Body.LinkPreviews
	if a := r.Body.Autonomy; a != nil {
		// workspace follows the workspace's default: no setting of its own
		change.Autonomy = new(identity.Autonomy(*a))
		if *a == api.ChannelChangeAutonomyWorkspace {
			change.Autonomy = new(identity.Autonomy(""))
		}
	}
	if set := r.Body.Assistant; set != nil {
		change.Assistant = &chat.AssistantSetting{Mode: chat.AssistantMode(set.Mode)}
		if set.ObserverId != nil {
			change.Assistant.ObserverID = uuid.UUID(*set.ObserverId)
		}
	}
	c, err := h.parts.Channels.UpdateChannel(ctx, uuid.UUID(r.ChannelId), change)
	if err != nil {
		return nil, err
	}
	return api.UpdateChannel200JSONResponse(toChannel(c)), nil
}

// JoinChannel implements api.StrictServerInterface.
func (h *Handlers) JoinChannel(ctx context.Context, r api.JoinChannelRequestObject) (api.JoinChannelResponseObject, error) {
	c, err := h.parts.Channels.Join(ctx, uuid.UUID(r.ChannelId))
	if err != nil {
		return nil, err
	}
	return api.JoinChannel200JSONResponse(toChannel(c)), nil
}

// ListChannelMembers implements api.StrictServerInterface.
func (h *Handlers) ListChannelMembers(ctx context.Context, r api.ListChannelMembersRequestObject) (api.ListChannelMembersResponseObject, error) {
	members, err := h.service.Members(ctx, uuid.UUID(r.ChannelId))
	if err != nil {
		return nil, err
	}
	through, err := h.parts.GroupLinks.Through(ctx, uuid.UUID(r.ChannelId))
	if err != nil {
		return nil, err
	}
	items := make([]api.Member, len(members))
	for i, m := range members {
		items[i] = toMember(m)
		if groups := through[m.UserID]; len(groups) > 0 {
			ids := make([]types.UUID, len(groups))
			for j, g := range groups {
				ids[j] = types.UUID(g)
			}
			items[i].Groups = &ids
		}
	}
	return api.ListChannelMembers200JSONResponse{Items: items}, nil
}

// AddChannelMember implements api.StrictServerInterface.
func (h *Handlers) AddChannelMember(ctx context.Context, r api.AddChannelMemberRequestObject) (api.AddChannelMemberResponseObject, error) {
	m, err := h.parts.Channels.AddMember(ctx, uuid.UUID(r.ChannelId), uuid.UUID(r.Body.UserId))
	if err != nil {
		return nil, err
	}
	return api.AddChannelMember200JSONResponse(toMember(m)), nil
}

// AddChannelGroup implements api.StrictServerInterface.
func (h *Handlers) AddChannelGroup(ctx context.Context, r api.AddChannelGroupRequestObject) (api.AddChannelGroupResponseObject, error) {
	added, err := h.parts.Channels.AddGroup(ctx, uuid.UUID(r.ChannelId), uuid.UUID(r.Body.GroupId))
	if err != nil {
		return nil, err
	}
	items := make([]api.Member, len(added))
	for i, m := range added {
		items[i] = toMember(m)
	}
	return api.AddChannelGroup200JSONResponse{Items: items}, nil
}

// RemoveChannelMember implements api.StrictServerInterface.
func (h *Handlers) RemoveChannelMember(ctx context.Context, r api.RemoveChannelMemberRequestObject) (api.RemoveChannelMemberResponseObject, error) {
	if err := h.parts.Channels.RemoveMember(ctx, uuid.UUID(r.ChannelId), uuid.UUID(r.UserId)); err != nil {
		return nil, err
	}
	return api.RemoveChannelMember204Response{}, nil
}
