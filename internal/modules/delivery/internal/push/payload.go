// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package push

import (
	"context"
	"encoding/json/v2"
	"log/slog"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// pushPayload is what the service worker shows: a title naming who sent
// it, as the person sees them, after an important or urgent message's
// priority; a line naming the conversation and why, never message text
// (ADR 0006); the page to open and a tag that folds pushes of one
// conversation into one alert, the alert's id, and those of alerts read
// elsewhere, which the browser closes (read, to forget once it was told),
// and the number for the app's icon.
// It is encrypted for the browser, so the push service reads none of it.
func (s *Service) pushPayload(ctx context.Context, p push, n notify.Notification, id uuid.UUID) (payload []byte, read []uuid.UUID, err error) {
	c, err := s.Directory.Contact(ctx, p.RecipientID)
	if err != nil {
		return nil, nil, err
	}
	place := ""
	if p.ChannelID != (uuid.UUID{}) {
		names, err := s.Directory.Places(ctx, p.RecipientID, []uuid.UUID{p.ChannelID})
		if err != nil {
			return nil, nil, err
		}
		place = names[p.ChannelID]
	}
	sender, workspace, err := s.sender(ctx, p.RecipientID, n.ActorID)
	if err != nil {
		return nil, nil, err
	}
	read, err = s.Store.AlertsRead(ctx, p.RecipientID, maxRead)
	if err != nil {
		return nil, nil, err
	}
	// Thread lets the browser close a reply's alert when the thread is read
	// there, not when only the conversation's main view is (worker's
	// closeAlerts).
	payload, err = json.Marshal(struct {
		Title  string      `json:"title"`
		Body   string      `json:"body"`
		URL    string      `json:"url"`
		Tag    string      `json:"tag"`
		Thread uuid.UUID   `json:"thread,omitzero"`
		ID     uuid.UUID   `json:"id"`
		Read   []uuid.UUID `json:"read,omitempty"`
		Open   *int        `json:"open,omitempty"`
	}{
		pushTitle(c.Language, p.Priority, sender, workspace), pushLine(c.Language, n, place, sender.Name), pushPath(p, n.Link),
		pushTag(p), p.ThreadRootID, id, read, s.open(ctx, p.RecipientID, c.Role),
	})
	return payload, read, err
}

// open is how many items ask for the person (Notify.OpenItems), which the
// browser shows on the installed app's icon while no page of it is open to
// count; nil, which leaves the icon as it is, when they could not be
// counted: the push matters more.
func (s *Service) open(ctx context.Context, userID uuid.UUID, role identity.Role) *int {
	open, err := s.Notify.OpenItems(identity.WithPrincipal(ctx, identity.Principal{UserID: userID, Role: role}))
	if err != nil {
		s.Logger.WarnContext(ctx, "count for the app's icon failed", slog.String("user_id", userID.String()), slog.Any("error", err))
		return nil
	}
	return new(open)
}

// sender is who sent what a push tells of, as the person sees them, and
// the workspace's name, which the sender's may not pass for; nobody for
// a notice nobody sent or a sender the person may not see.
func (s *Service) sender(ctx context.Context, recipientID, actorID uuid.UUID) (delivery.Actor, string, error) {
	if actorID == (uuid.UUID{}) {
		return delivery.Actor{}, "", nil
	}
	names, err := s.Directory.Actors(ctx, recipientID, []uuid.UUID{actorID})
	if err != nil || names[actorID].Name == "" {
		return delivery.Actor{}, "", err
	}
	workspace, err := s.Directory.WorkspaceName(ctx)
	return names[actorID], workspace, err
}

func pushPath(p push, link string) string {
	switch {
	case p.MessageID != (uuid.UUID{}):
		return "/messages/" + p.MessageID.String()
	case p.ChannelID != (uuid.UUID{}):
		return "/channels/" + p.ChannelID.String()
	case link != "":
		return link
	}
	return "/"
}

func pushTag(p push) string {
	if p.ChannelID != (uuid.UUID{}) {
		return p.ChannelID.String()
	}
	return p.about().String()
}
