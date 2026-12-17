// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/changes"
)

// ListChannelChanges implements api.StrictServerInterface.
func (h *Handlers) ListChannelChanges(ctx context.Context, r api.ListChannelChangesRequestObject) (api.ListChannelChangesResponseObject, error) {
	var since int64
	if r.Params.Since != nil {
		since = *r.Params.Since
	}
	limit := 0
	if r.Params.Limit != nil {
		limit = *r.Params.Limit
	}
	c, err := h.parts.Changes.Of(ctx, uuid.UUID(r.ChannelId), since, limit)
	if err != nil {
		return nil, err
	}
	out := api.ChannelChangeEntryList{Items: make([]api.ChannelChangeEntry, len(c.Items)), Seq: c.Seq, Reset: c.Reset}
	for i, item := range c.Items {
		out.Items[i] = toChange(item)
	}
	return api.ListChannelChanges200JSONResponse(out), nil
}

func toChange(c changes.Change) api.ChannelChangeEntry {
	return api.ChannelChangeEntry{Seq: c.Seq, Kind: string(c.Kind), MessageId: idOrNil(c.MessageID), ThreadRootId: idOrNil(c.ThreadRootID)}
}

// SyncChanges implements api.StrictServerInterface.
func (h *Handlers) SyncChanges(ctx context.Context, r api.SyncChangesRequestObject) (api.SyncChangesResponseObject, error) {
	cursor := ""
	if r.Params.Cursor != nil {
		cursor = *r.Params.Cursor
	}
	s, err := h.parts.Changes.Sync(ctx, cursor)
	if err != nil {
		return nil, err
	}
	out := api.Sync{
		Cursor: s.Cursor, Reset: s.Reset, Channels: make([]api.ChannelHead, len(s.Channels)),
		Changes: make([]api.PersonalChange, len(s.Personal)), Threads: make([]api.ThreadHead, len(s.Threads)),
	}
	for i, c := range s.Channels {
		out.Channels[i] = toHead(c)
	}
	for i, c := range s.Personal {
		out.Changes[i] = api.PersonalChange{
			Kind: string(c.Kind), ChannelId: idOrNil(c.ChannelID), MessageId: idOrNil(c.MessageID), ThreadRootId: idOrNil(c.ThreadRootID),
		}
	}
	for i, t := range s.Threads {
		out.Threads[i] = api.ThreadHead{ChannelId: types.UUID(t.ChannelID), ThreadRootId: types.UUID(t.RootID), Seq: t.Seq}
	}
	return api.SyncChanges200JSONResponse(out), nil
}

// idOrNil is an id as the API leaves out a zero one.
func idOrNil(id uuid.UUID) *types.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	return new(types.UUID(id))
}

// toHead is a conversation's positions as the API names them.
func toHead(h chat.Head) api.ChannelHead {
	return api.ChannelHead{ChannelId: types.UUID(h.ChannelID), Seq: h.Seq, LastMsgSeq: h.LastMsgSeq,
		LastBroadcastSeq: h.LastBroadcastSeq, LastMetaSeq: h.LastMetaSeq, ReadSeq: h.ReadSeq}
}
