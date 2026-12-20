// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the notification operations of api/openapi.yaml
// (tag "notifications") by calling notify's parts.
package httpapi

import (
	"errors"
	"net/http"
	"time"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/availability"
	"github.com/data-insights-ai/aiyori/internal/notify/inbox"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
	"github.com/data-insights-ai/aiyori/internal/notify/waiting"
)

// Handlers implements the notifications part of api.StrictServerInterface.
type Handlers struct {
	parts Parts
	now   func() time.Time
}

// Parts are notify's parts the handlers answer with.
type Parts struct {
	Inbox        *inbox.Service
	Preferences  *preferences.Service
	Availability *availability.Service
	Waiting      *waiting.Service
}

// NewHandlers returns the handlers on notify's parts.
func NewHandlers(parts Parts) *Handlers {
	return &Handlers{parts: parts, now: time.Now}
}

// Status maps a notify error to its HTTP status; false for any other error.
func Status(err error) (int, bool) {
	switch {
	case errors.Is(err, notify.ErrNotFound):
		return http.StatusNotFound, true
	case errors.Is(err, notify.ErrInvalidInput):
		return http.StatusUnprocessableEntity, true
	case errors.Is(err, notify.ErrConflict):
		return http.StatusConflict, true
	}
	return 0, false
}

// Detail reports whether err's text may go to the client: it names a
// field.
func Detail(err error) bool {
	return errors.Is(err, notify.ErrInvalidInput) || errors.Is(err, notify.ErrConflict)
}

func optional(id uuid.UUID) *types.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	return new(types.UUID(id))
}

func optionalTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return new(t)
}

func toNotification(n notify.Notification) api.Notification {
	out := api.Notification{
		Id: types.UUID(n.ID), Source: string(n.Source), CreatedAt: n.CreatedAt, ReadAt: n.ReadAt,
		ChannelId: optional(n.ChannelID), MessageId: optional(n.MessageID), ThreadRootId: optional(n.ThreadRootID),
		ActorId: optional(n.ActorID),
	}
	// A subject without an id is one from before notify stored ids: the
	// kind alone names nothing for a client.
	if n.Subject.ID != (uuid.UUID{}) {
		out.Subject = &api.NotificationSubject{Kind: n.Subject.Kind, Id: types.UUID(n.Subject.ID)}
	}
	if n.Silenced != "" {
		out.SilencedBy = new(api.NotificationSilencedBy(n.Silenced))
	}
	if n.Answer != "" {
		out.Answer = new(api.NotificationAnswer(n.Answer))
	}
	if n.Priority != "" {
		out.Priority = new(api.NotificationPriority(n.Priority))
	}
	if n.Source == notify.SourceReaction && len(n.Reactions.People) > 0 {
		out.Reactions = toReactions(n.Reactions)
	}
	return out
}

func toNotifications(in []notify.Notification) []api.Notification {
	out := make([]api.Notification, len(in))
	for i, n := range in {
		out[i] = toNotification(n)
	}
	return out
}

// shownReactors bounds the reactors an entry names; the rest it counts.
const shownReactors = 10

func toReactions(r notify.Reacted) *api.NotificationReactions {
	people := r.People[:min(len(r.People), shownReactors)]
	ids := make([]types.UUID, len(people))
	for i, id := range people {
		ids[i] = types.UUID(id)
	}
	return &api.NotificationReactions{Emoji: r.Emoji, UserIds: ids, People: len(r.People)}
}
