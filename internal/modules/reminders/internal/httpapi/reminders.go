// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
)

// ListReminders implements api.RemindersOperations.
func (h *Handlers) ListReminders(ctx context.Context, r api.ListRemindersRequestObject) (api.ListRemindersResponseObject, error) {
	p, err := h.service.Reminders(ctx, reminders.ReminderQuery{Due: r.Params.Due, Cursor: maybe.Value(r.Params.Cursor), Limit: maybe.Value(r.Params.Limit)})
	if err != nil {
		return nil, err
	}
	items, next := module.AnswerPage(p, toReminder)
	return api.ListReminders200JSONResponse{Items: items, NextCursor: next}, nil
}

// CreateReminder implements api.RemindersOperations.
func (h *Handlers) CreateReminder(ctx context.Context, r api.CreateReminderRequestObject) (api.CreateReminderResponseObject, error) {
	in := reminders.NewReminder{MessageID: uuid.UUID(maybe.Value(r.Body.MessageId)), RemindAt: r.Body.RemindAt}
	if r.Body.Text != nil {
		in.Text = *r.Body.Text
	}
	rem, err := h.service.Remind(ctx, in)
	if err != nil {
		return nil, err
	}
	return api.CreateReminder201JSONResponse(toReminder(rem)), nil
}

// GetReminder implements api.RemindersOperations.
func (h *Handlers) GetReminder(ctx context.Context, r api.GetReminderRequestObject) (api.GetReminderResponseObject, error) {
	rem, err := h.service.Reminder(ctx, uuid.UUID(r.ReminderId))
	if err != nil {
		return nil, err
	}
	return api.GetReminder200JSONResponse(toReminder(rem)), nil
}

// UpdateReminder implements api.RemindersOperations.
func (h *Handlers) UpdateReminder(ctx context.Context, r api.UpdateReminderRequestObject) (api.UpdateReminderResponseObject, error) {
	rem, err := h.service.UpdateReminder(ctx, uuid.UUID(r.ReminderId), reminders.ReminderChange{Text: r.Body.Text, RemindAt: r.Body.RemindAt})
	if err != nil {
		return nil, err
	}
	return api.UpdateReminder200JSONResponse(toReminder(rem)), nil
}

// CompleteReminder implements api.RemindersOperations.
func (h *Handlers) CompleteReminder(ctx context.Context, r api.CompleteReminderRequestObject) (api.CompleteReminderResponseObject, error) {
	if err := h.service.CompleteReminder(ctx, uuid.UUID(r.ReminderId)); err != nil {
		return nil, err
	}
	return api.CompleteReminder204Response{}, nil
}

func toReminder(r reminders.Reminder) api.Reminder {
	return api.Reminder{
		Id: types.UUID(r.ID), ChannelId: optionalID(r.ChannelID), MessageId: optionalID(r.MessageID), Text: r.Text,
		RemindAt: r.RemindAt, Due: r.Due(), DueAt: optionalTime(r.DueAt), CreatedAt: r.CreatedAt,
		SetBy: optionalID(r.SetBy),
	}
}
