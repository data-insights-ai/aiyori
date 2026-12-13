// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
)

// ListScheduledMessages implements api.ScheduledmessagesOperations.
func (h *Handlers) ListScheduledMessages(ctx context.Context, r api.ListScheduledMessagesRequestObject) (api.ListScheduledMessagesResponseObject, error) {
	p, err := h.service.ScheduledMessages(ctx, maybe.Value(r.Params.Cursor), maybe.Value(r.Params.Limit))
	if err != nil {
		return nil, err
	}
	items, next := module.AnswerPage(p, toScheduled)
	return api.ListScheduledMessages200JSONResponse{Items: items, NextCursor: next}, nil
}

// ScheduleMessage implements api.ScheduledmessagesOperations.
func (h *Handlers) ScheduleMessage(ctx context.Context, r api.ScheduleMessageRequestObject) (api.ScheduleMessageResponseObject, error) {
	m, err := h.service.Schedule(ctx, scheduledmessages.NewScheduled{
		ChannelID: uuid.UUID(r.Body.ChannelId), ThreadRootID: uuid.UUID(maybe.Value(r.Body.ThreadRootId)),
		AlsoInChannel: r.Body.AlsoInChannel != nil && *r.Body.AlsoInChannel,
		Priority:      module.PriorityFromAPI(r.Body.Priority),
		Markdown:      r.Body.Markdown, SendAt: r.Body.SendAt,
		AttachmentIDs: fromAPI(maybe.Value(r.Body.AttachmentIds)),
	})
	if err != nil {
		return nil, err
	}
	return api.ScheduleMessage201JSONResponse(toScheduled(m)), nil
}

// GetScheduledMessage implements api.ScheduledmessagesOperations.
func (h *Handlers) GetScheduledMessage(ctx context.Context, r api.GetScheduledMessageRequestObject) (api.GetScheduledMessageResponseObject, error) {
	m, err := h.service.ScheduledMessage(ctx, uuid.UUID(r.ScheduledMessageId))
	if err != nil {
		return nil, err
	}
	return api.GetScheduledMessage200JSONResponse(toScheduled(m)), nil
}

// UpdateScheduledMessage implements api.ScheduledmessagesOperations.
func (h *Handlers) UpdateScheduledMessage(ctx context.Context, r api.UpdateScheduledMessageRequestObject) (api.UpdateScheduledMessageResponseObject, error) {
	m, err := h.service.UpdateScheduled(ctx, uuid.UUID(r.ScheduledMessageId), scheduledmessages.ScheduledChange{Markdown: r.Body.Markdown, SendAt: r.Body.SendAt})
	if err != nil {
		return nil, err
	}
	return api.UpdateScheduledMessage200JSONResponse(toScheduled(m)), nil
}

// CancelScheduledMessage implements api.ScheduledmessagesOperations.
func (h *Handlers) CancelScheduledMessage(ctx context.Context, r api.CancelScheduledMessageRequestObject) (api.CancelScheduledMessageResponseObject, error) {
	if err := h.service.CancelScheduled(ctx, uuid.UUID(r.ScheduledMessageId)); err != nil {
		return nil, err
	}
	return api.CancelScheduledMessage204Response{}, nil
}

func toScheduled(m scheduledmessages.Scheduled) api.ScheduledMessage {
	out := api.ScheduledMessage{
		Id: types.UUID(m.ID), ChannelId: types.UUID(m.ChannelID), ThreadRootId: optionalID(m.ThreadRootID),
		Markdown: m.Markdown, SendAt: m.SendAt, State: api.ScheduledMessageState(m.State),
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt, Priority: module.PriorityToAPI(m.Priority),
	}
	if m.ThreadRootID != (uuid.UUID{}) {
		out.AlsoInChannel = new(m.AlsoInChannel)
	}
	if m.Failure != "" {
		out.Failure = new(api.ScheduledMessageFailure(m.Failure))
	}
	if m.MessageID != (uuid.UUID{}) {
		out.Sending = new(true)
	}
	if len(m.AttachmentIDs) > 0 {
		out.AttachmentIds = new(toAPI(m.AttachmentIDs))
	}
	return out
}

// GetScheduleSummary implements api.ScheduledmessagesOperations.
func (h *Handlers) GetScheduleSummary(ctx context.Context, _ api.GetScheduleSummaryRequestObject) (api.GetScheduleSummaryResponseObject, error) {
	s, err := h.service.Summary(ctx, h.drafts, h.reminders)
	if err != nil {
		return nil, err
	}
	drafted := make([]types.UUID, len(s.DraftChannels))
	for i, id := range s.DraftChannels {
		drafted[i] = types.UUID(id)
	}
	return api.GetScheduleSummary200JSONResponse{
		Drafts: s.Drafts, Scheduled: s.Scheduled, Failed: s.Failed, DueReminders: s.DueReminders, DraftChannelIds: drafted,
	}, nil
}
