// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package push

import (
	"context"
	"encoding/json/v2"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// pushPayload is what the service worker shows: a title naming who sent
// it, as the person sees them, after an important or urgent message's
// priority; a line naming the conversation and why, never message text
// (ADR 0006); the page to open and a tag that folds pushes of one
// conversation into one alert, and the pages of alerts read elsewhere, which
// the browser closes; read are their messages, to forget once it was told.
// It is encrypted for the browser, so the push service reads none of it.
func (s *Service) pushPayload(ctx context.Context, p push, n notify.Notification) (payload []byte, read []uuid.UUID, err error) {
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
	paths, read, err := s.readPaths(ctx, p.RecipientID)
	if err != nil {
		return nil, nil, err
	}
	// Thread lets the browser close a reply's alert when the thread is read
	// there, not when only the conversation's main view is (worker's
	// closeAlerts).
	payload, err = json.Marshal(struct {
		Title  string    `json:"title"`
		Body   string    `json:"body"`
		URL    string    `json:"url"`
		Tag    string    `json:"tag"`
		Thread uuid.UUID `json:"thread,omitzero"`
		Read   []string  `json:"read,omitempty"`
	}{pushTitle(c.Language, p.Priority, sender, workspace), pushLine(c.Language, n, place, sender.Name), pushPath(p, n.Link), pushTag(p), p.ThreadRootID, paths})
	return payload, read, err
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
		return messagePath(p.MessageID)
	case p.ChannelID != (uuid.UUID{}):
		return "/channels/" + p.ChannelID.String()
	case link != "":
		return link
	}
	return "/"
}

// messagePath is the page that opens a message.
func messagePath(id uuid.UUID) string { return "/messages/" + id.String() }

func pushTag(p push) string {
	if p.ChannelID != (uuid.UUID{}) {
		return p.ChannelID.String()
	}
	return p.about().String()
}
