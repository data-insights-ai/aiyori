// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package push

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// The reasons a push waits or is dropped besides notify's holds
// (notify.Hold): the person is using Aiyori right now (it waits), it
// waited too long, push is off, they may no longer hear of the
// conversation, no browser is subscribed, they read it before their push
// delay ended, or a message at the level all no longer alerts them by
// then (mute, do not disturb, a lower push level).
const (
	reasonAttending      = "attending"
	reasonOld            = "too old"
	reasonOff            = "push off"
	reasonLeft           = "left"
	reasonNoSubscription = "no subscription"
	reasonRead           = "read"
	reasonNotAll         = "not all"
)

// droppedIf logs a dropped push and why when dropped is true: one line at
// info, with the person and the notification or message it was about,
// never what it says.
func (s *Service) droppedIf(ctx context.Context, dropped bool, p push, reason string) {
	if dropped {
		s.Logger.InfoContext(ctx, "push dropped", slog.String("reason", reason),
			slog.String("user_id", p.RecipientID.String()), slog.String("about", p.about().String()))
	}
}

// later handles a push to someone attending: the tab in front of them
// tells them, so it waits for their push delay and goes then to all their
// browsers while it is still unread (Delayed); with no delay it goes now.
func (s *Service) later(ctx context.Context, p push) error {
	c, err := s.Store.ChoiceOf(ctx, p.RecipientID)
	if err != nil || !c.Push {
		s.droppedIf(ctx, err == nil, p, reasonOff)
		return err
	}
	if c.PushDelay == 0 {
		return s.sendPush(ctx, p)
	}
	s.Logger.InfoContext(ctx, "push waits", slog.String("reason", reasonAttending),
		slog.String("user_id", p.RecipientID.String()), slog.String("about", p.about().String()))
	if s.Later == nil {
		return nil
	}
	payload, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return s.Later.Schedule(ctx, p.CreatedAt.Add(c.PushDelay), payload)
}

// Delayed sends a push that waited for the person's push delay
// (delivery.Later's job) to all their browsers, whether or not they are
// using Aiyori, when what it tells of is still unread and nothing holds
// it back by now: mute, do not disturb or the push level, judged again
// as they are when it goes (held). Once per message like any push
// (ClaimPush), so one that went meanwhile goes not again.
func (s *Service) Delayed(ctx context.Context, payload []byte) error {
	var p push
	if err := json.Unmarshal(payload, &p); err != nil || p.RecipientID == (uuid.UUID{}) {
		return fmt.Errorf("delivery: a delayed push without its person: %w", err)
	}
	if s.Push == nil {
		return nil
	}
	if s.Now().Sub(p.CreatedAt) > delivery.PushMaxAge {
		s.droppedIf(ctx, true, p, reasonOld)
		return nil
	}
	unread, err := s.unread(ctx, p)
	if err != nil || !unread {
		s.droppedIf(ctx, err == nil, p, reasonRead)
		return err
	}
	if hold, err := s.held(ctx, p); err != nil || hold != "" {
		s.droppedIf(ctx, err == nil, p, hold)
		return err
	}
	return s.sendPush(ctx, p)
}

// held is why a push that waited does not go now, empty when it goes:
// a notification's, a direct message's or a thread reply's by
// notify.PushHeld, a message's at the level all when the person no longer
// gets every message of the conversation (notify.PushingAll: mute, do not
// disturb, the push level).
func (s *Service) held(ctx context.Context, p push) (string, error) {
	if p.NotificationID != (uuid.UUID{}) {
		n, err := s.Notify.Notification(ctx, p.NotificationID)
		if err != nil {
			return "", err
		}
		hold, err := s.Notify.PushHeld(ctx, n)
		return string(hold), err
	}
	if p.Source != SourceMessage {
		hold, err := s.Notify.PushHeld(ctx, p.notification())
		return string(hold), err
	}
	wanting, err := s.Notify.PushingAll(ctx, p.ChannelID, []uuid.UUID{p.RecipientID})
	if err != nil || len(wanting) != 0 {
		return "", err
	}
	return reasonNotAll, nil
}

// unread tells whether the person has read neither the notification nor
// the message a push tells of, in its conversation or, for a reply, in
// its thread; of reactions, the entry alone.
func (s *Service) unread(ctx context.Context, p push) (bool, error) {
	if p.NotificationID != (uuid.UUID{}) {
		n, err := s.Notify.Notification(ctx, p.NotificationID)
		if errors.Is(err, notify.ErrNotFound) || err == nil && !n.Unread() {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}
	if p.MessageID == (uuid.UUID{}) || p.Source == notify.SourceReaction {
		// The reactions are to the person's own message: their entry alone
		// says whether they saw them.
		return true, nil
	}
	unread, err := s.Messages.Unread(ctx, p.RecipientID, p.ChannelID, p.ThreadRootID, p.MessageID)
	if errors.Is(err, chat.ErrNotFound) {
		return false, nil
	}
	return unread, err
}
