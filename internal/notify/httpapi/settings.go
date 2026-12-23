// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"fmt"
	"time"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
)

// GetNotificationSettings implements api.StrictServerInterface.
func (h *Handlers) GetNotificationSettings(ctx context.Context, _ api.GetNotificationSettingsRequestObject) (api.GetNotificationSettingsResponseObject, error) {
	p, err := h.parts.Preferences.Preferences(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetNotificationSettings200JSONResponse(toSettings(p)), nil
}

// UpdateNotificationSettings implements api.StrictServerInterface.
func (h *Handlers) UpdateNotificationSettings(
	ctx context.Context, req api.UpdateNotificationSettingsRequestObject,
) (api.UpdateNotificationSettingsResponseObject, error) {
	schedule, err := fromSchedule(req.Body.Schedule)
	if err != nil {
		return nil, err
	}
	p, err := h.parts.Preferences.UpdateSettings(ctx, preferences.SettingsChange{
		Level: notify.Level(req.Body.Level), PushLevel: level(req.Body.PushLevel), Sound: req.Body.Sound == nil || *req.Body.Sound,
		Keywords: req.Body.Keywords, TimeZone: req.Body.TimeZone, Schedule: schedule,
		Reactions: (*notify.Reactions)(req.Body.Reactions), AssistantReactions: req.Body.AgentReactions,
	})
	if err != nil {
		return nil, err
	}
	return api.UpdateNotificationSettings200JSONResponse(toSettings(p)), nil
}

// SetDoNotDisturb implements api.StrictServerInterface.
func (h *Handlers) SetDoNotDisturb(ctx context.Context, req api.SetDoNotDisturbRequestObject) (api.SetDoNotDisturbResponseObject, error) {
	var until time.Time
	switch b := req.Body; {
	case b.Minutes != nil && b.Until == nil:
		until = h.now().Add(time.Duration(*b.Minutes) * time.Minute)
	case b.Until != nil && b.Minutes == nil:
		until = *b.Until
	default:
		return nil, fmt.Errorf("%w: minutes or until: exactly one", notify.ErrInvalidInput)
	}
	p, err := h.parts.Preferences.SetDND(ctx, until)
	if err != nil {
		return nil, err
	}
	return api.SetDoNotDisturb200JSONResponse(toSettings(p)), nil
}

// EndDoNotDisturb implements api.StrictServerInterface.
func (h *Handlers) EndDoNotDisturb(ctx context.Context, _ api.EndDoNotDisturbRequestObject) (api.EndDoNotDisturbResponseObject, error) {
	p, err := h.parts.Preferences.EndDND(ctx)
	if err != nil {
		return nil, err
	}
	return api.EndDoNotDisturb200JSONResponse(toSettings(p)), nil
}

// HidePresence implements api.StrictServerInterface.
func (h *Handlers) HidePresence(ctx context.Context, _ api.HidePresenceRequestObject) (api.HidePresenceResponseObject, error) {
	p, err := h.parts.Preferences.SetAppearOffline(ctx, true)
	if err != nil {
		return nil, err
	}
	return api.HidePresence200JSONResponse(toSettings(p)), nil
}

// ShowPresence implements api.StrictServerInterface.
func (h *Handlers) ShowPresence(ctx context.Context, _ api.ShowPresenceRequestObject) (api.ShowPresenceResponseObject, error) {
	p, err := h.parts.Preferences.SetAppearOffline(ctx, false)
	if err != nil {
		return nil, err
	}
	return api.ShowPresence200JSONResponse(toSettings(p)), nil
}

// SetChannelNotificationSettings implements api.StrictServerInterface.
func (h *Handlers) SetChannelNotificationSettings(
	ctx context.Context, req api.SetChannelNotificationSettingsRequestObject,
) (api.SetChannelNotificationSettingsResponseObject, error) {
	c := notify.ChannelSettings{
		ChannelID: uuid.UUID(req.ChannelId), Level: level(req.Body.Level), PushLevel: level(req.Body.PushLevel), Muted: req.Body.Muted,
		IgnoreBroadcasts: req.Body.IgnoreBroadcasts != nil && *req.Body.IgnoreBroadcasts,
	}
	saved, err := h.parts.Preferences.SetChannel(ctx, c)
	if err != nil {
		return nil, err
	}
	return api.SetChannelNotificationSettings200JSONResponse(toChannelSettings(saved)), nil
}

// ListAvailability implements api.StrictServerInterface.
func (h *Handlers) ListAvailability(ctx context.Context, req api.ListAvailabilityRequestObject) (api.ListAvailabilityResponseObject, error) {
	ids := make([]uuid.UUID, len(req.Params.UserIds))
	for i, id := range req.Params.UserIds {
		ids[i] = uuid.UUID(id)
	}
	all, err := h.parts.Availability.Availability(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := api.ListAvailability200JSONResponse{Items: make([]api.Availability, len(all))}
	for i, a := range all {
		out.Items[i] = api.Availability{UserId: types.UUID(a.UserID), DoNotDisturb: a.DoNotDisturb}
	}
	return out, nil
}

func toSettings(p preferences.Preferences) api.NotificationSettings {
	channels := make([]api.ChannelNotificationSettings, len(p.Channels))
	for i, c := range p.Channels {
		channels[i] = toChannelSettings(c)
	}
	dnd := api.DoNotDisturbStatus{Active: p.DND.Active, ChangesAt: optionalTime(p.DND.ChangesAt)}
	if p.DND.Reason != "" {
		dnd.Reason = new(api.DoNotDisturbStatusReason(p.DND.Reason))
	}
	if !p.DNDUntil.IsZero() && p.DND.Reason == notify.ReasonManual {
		dnd.Until = new(p.DNDUntil)
	}
	return api.NotificationSettings{
		Level: api.NotificationLevel(p.Level), PushLevel: apiLevel(p.PushLevel), Sound: p.Sound, Keywords: p.Keywords, TimeZone: p.TimeZone,
		Schedule: toSchedule(p.Schedule), DoNotDisturb: dnd, AppearOffline: p.AppearOffline, Channels: channels,
		Reactions: api.ReactionNotices(p.Reactions), AgentReactions: p.AssistantReactions,
		Push: p.Delivery.Push, PushDelay: api.PushDelay(notify.PushDelayName(p.Delivery.PushDelay)), Digest: toDigest(p.Delivery),
	}
}

func toChannelSettings(c notify.ChannelSettings) api.ChannelNotificationSettings {
	return api.ChannelNotificationSettings{
		ChannelId: types.UUID(c.ChannelID), Level: apiLevel(c.Level), PushLevel: apiLevel(c.PushLevel), Muted: c.Muted,
		IgnoreBroadcasts: c.IgnoreBroadcasts,
	}
}

// level is an optional level of the contract; empty when absent.
func level(l *api.NotificationLevel) notify.Level {
	if l == nil {
		return ""
	}
	return notify.Level(*l)
}

// apiLevel is an optional level as the contract has it; nil for empty.
func apiLevel(l notify.Level) *api.NotificationLevel {
	if l == "" {
		return nil
	}
	return new(api.NotificationLevel(l))
}

func toDigest(d notify.DeliveryView) api.DigestStatus {
	out := api.DigestStatus{Enabled: d.DigestHour >= 0, Confirmed: d.DigestConfirmed}
	if d.MissedEvery > 0 {
		out.Missed = new(api.MissedMail(notify.MissedName(d.MissedEvery)))
	}
	if out.Enabled {
		out.Hour = new(d.DigestHour)
	}
	if !d.MailRefusedAt.IsZero() {
		out.RefusedAt = new(d.MailRefusedAt)
	}
	return out
}

// Settings answers with the caller's notification settings as
// getNotificationSettings does, for a module's operation that changes a
// part of them (module.Core.NotificationSettings: the delivery module's
// push and digest).
func Settings(prefs *preferences.Service) func(context.Context) (api.NotificationSettings, error) {
	return func(ctx context.Context) (api.NotificationSettings, error) {
		p, err := prefs.Preferences(ctx)
		if err != nil {
			return api.NotificationSettings{}, err
		}
		return toSettings(p), nil
	}
}
