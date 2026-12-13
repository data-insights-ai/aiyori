// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// ListPins implements api.StrictServerInterface.
func (h *Handlers) ListPins(ctx context.Context, r api.ListPinsRequestObject) (api.ListPinsResponseObject, error) {
	pins, err := h.parts.Organizing.Pins(ctx, uuid.UUID(r.ChannelId))
	if err != nil {
		return nil, err
	}
	items := make([]api.Pin, len(pins))
	for i, p := range pins {
		items[i] = api.Pin{Message: ToMessage(ctx, p.Message), PinnedBy: types.UUID(p.PinnedBy), PinnedAt: p.PinnedAt}
	}
	return api.ListPins200JSONResponse{Items: items}, nil
}

// PinMessage implements api.StrictServerInterface.
func (h *Handlers) PinMessage(ctx context.Context, r api.PinMessageRequestObject) (api.PinMessageResponseObject, error) {
	if err := h.parts.Organizing.Pin(ctx, uuid.UUID(r.MessageId)); err != nil {
		return nil, err
	}
	return api.PinMessage204Response{}, nil
}

// UnpinMessage implements api.StrictServerInterface.
func (h *Handlers) UnpinMessage(ctx context.Context, r api.UnpinMessageRequestObject) (api.UnpinMessageResponseObject, error) {
	if err := h.parts.Organizing.Unpin(ctx, uuid.UUID(r.MessageId)); err != nil {
		return nil, err
	}
	return api.UnpinMessage204Response{}, nil
}

// ListSavedMessages implements api.StrictServerInterface.
func (h *Handlers) ListSavedMessages(ctx context.Context, r api.ListSavedMessagesRequestObject) (api.ListSavedMessagesResponseObject, error) {
	before, err := paging.Cursor(r.Params.Cursor, chat.ErrInvalidInput)
	if err != nil {
		return nil, err
	}
	page, err := h.parts.Organizing.SavedMessages(ctx, before, limit(r.Params.Limit))
	if err != nil {
		return nil, err
	}
	items := make([]api.SavedMessage, len(page.Items))
	for i, s := range page.Items {
		items[i] = api.SavedMessage{Id: types.UUID(s.ID), Message: ToMessage(ctx, s.Message), SavedAt: s.SavedAt}
	}
	return api.ListSavedMessages200JSONResponse{Items: items, NextCursor: nextCursor(page.Next)}, nil
}

// SaveMessage implements api.StrictServerInterface.
func (h *Handlers) SaveMessage(ctx context.Context, r api.SaveMessageRequestObject) (api.SaveMessageResponseObject, error) {
	if err := h.parts.Organizing.Save(ctx, uuid.UUID(r.MessageId)); err != nil {
		return nil, err
	}
	return api.SaveMessage204Response{}, nil
}

// UnsaveMessage implements api.StrictServerInterface.
func (h *Handlers) UnsaveMessage(ctx context.Context, r api.UnsaveMessageRequestObject) (api.UnsaveMessageResponseObject, error) {
	if err := h.parts.Organizing.Unsave(ctx, uuid.UUID(r.MessageId)); err != nil {
		return nil, err
	}
	return api.UnsaveMessage204Response{}, nil
}

// SetMyStatus implements api.StrictServerInterface.
func (h *Handlers) SetMyStatus(ctx context.Context, r api.SetMyStatusRequestObject) (api.SetMyStatusResponseObject, error) {
	st, err := h.parts.Presence.SetStatus(ctx, presence.NewStatus{Emoji: r.Body.Emoji, Text: r.Body.Text, Until: r.Body.Until})
	if err != nil {
		return nil, err
	}
	return api.SetMyStatus200JSONResponse(toStatus(st)), nil
}

// ClearMyStatus implements api.StrictServerInterface.
func (h *Handlers) ClearMyStatus(ctx context.Context, _ api.ClearMyStatusRequestObject) (api.ClearMyStatusResponseObject, error) {
	if err := h.parts.Presence.ClearStatus(ctx); err != nil {
		return nil, err
	}
	return api.ClearMyStatus204Response{}, nil
}

func toStatus(st presence.Status) api.UserStatus {
	return api.UserStatus{UserId: types.UUID(st.UserID), Emoji: st.Emoji, Text: st.Text, Until: st.Until}
}

// ListPresence implements api.StrictServerInterface.
func (h *Handlers) ListPresence(ctx context.Context, r api.ListPresenceRequestObject) (api.ListPresenceResponseObject, error) {
	views, err := h.parts.Presence.ListPresence(ctx, ids(r.Params.UserIds))
	if err != nil {
		return nil, err
	}
	return api.ListPresence200JSONResponse(toPresenceList(views)), nil
}

// WatchPresence implements api.StrictServerInterface.
func (h *Handlers) WatchPresence(ctx context.Context, r api.WatchPresenceRequestObject) (api.WatchPresenceResponseObject, error) {
	views, err := h.parts.Presence.Watch(ctx, r.Body.ConnectionId, ids(r.Body.UserIds))
	if err != nil {
		return nil, err
	}
	return api.WatchPresence200JSONResponse(toPresenceList(views)), nil
}

func toPresenceList(views []presence.View) api.PresenceList {
	items := make([]api.Presence, len(views))
	for i, v := range views {
		items[i] = api.Presence{UserId: types.UUID(v.UserID), DoNotDisturb: v.DoNotDisturb}
		if v.Presence != "" {
			items[i].State = new(api.PresenceState(v.Presence))
		}
		if v.Status != nil {
			items[i].Status = new(toStatus(*v.Status))
		}
	}
	return api.PresenceList{Items: items}
}

// ReportActivity implements api.StrictServerInterface.
func (h *Handlers) ReportActivity(ctx context.Context, r api.ReportActivityRequestObject) (api.ReportActivityResponseObject, error) {
	if err := h.parts.Presence.ReportActivity(ctx, r.Body.Focused); err != nil {
		return nil, err
	}
	return api.ReportActivity204Response{}, nil
}

// SendTyping implements api.StrictServerInterface.
func (h *Handlers) SendTyping(ctx context.Context, r api.SendTypingRequestObject) (api.SendTypingResponseObject, error) {
	var root uuid.UUID
	if r.Body.ThreadRootId != nil {
		root = uuid.UUID(*r.Body.ThreadRootId)
	}
	if err := h.parts.Presence.Typing(ctx, uuid.UUID(r.ChannelId), root); err != nil {
		return nil, err
	}
	return api.SendTyping204Response{}, nil
}
