// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"encoding/json/v2"
	"io"
	"iter"
	"net/http"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/compliance"
	"github.com/data-insights-ai/aiyori/internal/notify"
	notifyprefs "github.com/data-insights-ai/aiyori/internal/notify/preferences"
)

// ExportMyData implements api.StrictServerInterface. The file is written
// while it is read, a page at a time; a read that fails leaves it without
// its closing brace, so no parser takes it as complete.
func (h *Handlers) ExportMyData(ctx context.Context, _ api.ExportMyDataRequestObject) (api.ExportMyDataResponseObject, error) {
	e, err := h.service.Export(ctx)
	if err != nil {
		return nil, err
	}
	body, w := io.Pipe()
	go func() { w.CloseWithError(writeExport(w, e)) }()
	name := "aiyori-export-" + e.At.UTC().Format("20060102T150405Z") + ".json"
	return export{disposition: `attachment; filename="` + name + `"`, body: body}, nil
}

// export streams the file; the generated response would hold it in memory.
type export struct {
	disposition string
	body        io.ReadCloser
}

// VisitExportMyDataResponse implements api.ExportMyDataResponseObject.
func (e export) VisitExportMyDataResponse(w http.ResponseWriter) error {
	defer func() { _ = e.body.Close() }()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", e.disposition)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, err := io.Copy(w, e.body)
	return err
}

// writer writes the object's fields in order and keeps the first error.
type writer struct {
	w   io.Writer
	sep string
	err error
}

func (o *writer) raw(s string) {
	if o.err == nil {
		_, o.err = io.WriteString(o.w, s)
	}
}

func (o *writer) value(v any) {
	if o.err == nil {
		o.err = json.MarshalWrite(o.w, v)
	}
}

func (o *writer) field(name string) {
	o.raw(o.sep + `"` + name + `":`)
	o.sep = ","
}

// Items implements module.ExportWriter.
func (o *writer) Items(name string, items iter.Seq2[any, error]) {
	array(o, name, items, func(v any) any { return v })
}

// array writes one field as an array of what seq yields, each turned by to.
func array[T, V any](o *writer, name string, seq iter.Seq2[T, error], to func(T) V) {
	o.field(name)
	o.raw("[")
	sep := ""
	for item, err := range seq {
		if o.err != nil {
			return
		}
		if err != nil {
			o.err = err
			return
		}
		o.raw(sep)
		o.value(to(item))
		sep = ","
	}
	o.raw("]")
}

func writeExport(w io.Writer, e compliance.Export) error {
	o := &writer{w: w}
	me := e.Account.User.ID
	o.raw("{")
	o.field("exportedAt")
	o.value(e.At.UTC())
	o.field("account")
	o.value(account(e))
	o.field("preferences")
	o.value(preferences(e))
	writeAccess(o, e)
	o.field("notificationSettings")
	o.value(notificationSettings(e.Notify))
	array(o, "channelNotificationSettings", all(e.Notify.Channels), channelSettings)
	writeChat(o, e.Chat)
	array(o, "reactions", all(e.Reactions), reaction)
	array(o, "messages", e.Messages, message)
	array(o, "notifications", e.Notifications, notification)
	for _, part := range e.Parts {
		part(o)
	}
	array(o, "auditEvents", e.Audit, func(ev audit.Event) api.ExportedAuditEvent { return auditEvent(ev, me) })
	o.raw("}")
	return o.err
}

func all[T any](items []T) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		for _, item := range items {
			if !yield(item, nil) {
				return
			}
		}
	}
}

func account(e compliance.Export) api.ExportedAccount {
	u, p := e.Account.User, e.Account.Profile
	return api.ExportedAccount{
		Id: types.UUID(u.ID), Email: u.Email, DisplayName: u.DisplayName, Role: api.Role(u.Role), CreatedAt: u.CreatedAt,
		Title: p.Title, Pronouns: p.Pronouns, TimeZone: p.TimeZone, Phone: p.Phone, EmailVisible: p.EmailVisible,
		TimeZoneHidden: new(p.TimeZoneHidden),
	}
}

func preferences(e compliance.Export) api.Preferences {
	p := e.Account.Preferences
	return api.Preferences{
		Theme: api.Theme(p.Theme), Density: api.Density(p.Density), Language: api.Language(p.Language),
		TimeFormat: api.TimeFormat(p.TimeFormat), SendKey: api.SendKey(p.SendKey),
		LinkPreviews: p.LinkPreviews, UnreadSection: p.UnreadSection, JoinLeave: p.JoinLeave, PreviewMyLinks: p.PreviewMyLinks,
	}
}

func notificationSettings(p notifyprefs.Preferences) api.ExportedNotificationSettings {
	out := api.ExportedNotificationSettings{
		Level: api.NotificationLevel(p.Level), Sound: p.Sound, Keywords: p.Keywords, TimeZone: p.TimeZone, ScheduleEnabled: p.Schedule.Enabled,
		Reactions: api.ReactionNotices(p.Reactions), AgentReactions: p.AssistantReactions,
	}
	if p.PushLevel != "" {
		out.PushLevel = new(api.NotificationLevel(p.PushLevel))
	}
	if !p.DNDUntil.IsZero() {
		out.DoNotDisturbUntil = new(p.DNDUntil.UTC())
	}
	return out
}

func channelSettings(c notify.ChannelSettings) api.ChannelNotificationSettings {
	out := api.ChannelNotificationSettings{ChannelId: types.UUID(c.ChannelID), Muted: c.Muted, IgnoreBroadcasts: c.IgnoreBroadcasts}
	if c.Level != "" {
		out.Level = new(api.NotificationLevel(c.Level))
	}
	if c.PushLevel != "" {
		out.PushLevel = new(api.NotificationLevel(c.PushLevel))
	}
	return out
}

func reaction(r chat.Reaction) api.ExportedReaction {
	return api.ExportedReaction{MessageId: types.UUID(r.MessageID), Emoji: r.Emoji, CreatedAt: r.CreatedAt}
}

func message(m records.AuthoredMessage) api.ExportedMessage {
	out := api.ExportedMessage{
		Id: types.UUID(m.ID), ChannelId: types.UUID(m.ChannelID), ThreadRootId: optional(m.ThreadRootID), CreatedAt: m.CreatedAt, EditedAt: m.EditedAt,
		Deleted: m.Deleted(), Encrypted: m.Encrypted, Text: m.Text,
	}
	if m.Typed {
		out.Command = new(true)
	}
	if m.Embedding != nil {
		out.Embedding = &api.ExportedEmbedding{Model: m.Embedding.Model, EmbeddedAt: m.Embedding.EmbeddedAt}
	}
	if s := m.System; s != nil {
		// What the person did in a channel: joined, left, added or removed
		// someone, changed a name, topic or description.
		out.System = &api.SystemEvent{Kind: api.SystemEventKind(s.Kind), UserId: optional(s.UserID), From: nonEmpty(s.From), To: nonEmpty(s.To)}
	}
	if !m.Deleted() { // a deleted message shows nothing of its words
		out.Cards = api.CardsOf(m.Cards)
	}
	return out
}

// nonEmpty is nil for empty text.
func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func notification(n notify.Notification) api.ExportedNotification {
	return api.ExportedNotification{
		Id: types.UUID(n.ID), Source: string(n.Source), ChannelId: optional(n.ChannelID), MessageId: optional(n.MessageID),
		ActorId: optional(n.ActorID), CreatedAt: n.CreatedAt, ReadAt: n.ReadAt,
	}
}

func auditEvent(e audit.Event, me uuid.UUID) api.ExportedAuditEvent {
	actor := compliance.NamesAsActor(e, me)
	as := api.ExportedAuditEventAs("target")
	if actor {
		as = "actor"
	}
	out := api.ExportedAuditEvent{At: e.At.UTC(), Action: api.AuditAction(e.Action), Target: e.Target, Outcome: api.ExportedAuditEventOutcome(e.Outcome), As: as}
	// The address is the actor's: another person's when they acted on this one.
	if actor && e.IP != "" {
		out.Ip = new(e.IP)
	}
	return out
}

func optional(id uuid.UUID) *types.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	return new(types.UUID(id))
}
