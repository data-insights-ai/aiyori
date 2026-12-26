// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package fanout

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Deliver takes one message of a producer from the outbox. The relay calls
// it, after a failure again, so a request reaches each recipient once.
func (s *Service) Deliver(ctx context.Context, messageType string, payload []byte) error {
	m, err := notify.Decode(messageType, payload)
	if err != nil {
		return err
	}
	switch m := m.(type) {
	case notify.Request:
		return s.request(ctx, m)
	case notify.Seen:
		return s.seen(ctx, m)
	case notify.Gone:
		return s.gone(ctx, m)
	}
	return nil
}

// request stores a notification for each recipient and tells them. Every
// notification is kept; whether it alerts follows the recipient's
// settings at this moment.
func (s *Service) request(ctx context.Context, r notify.Request) error {
	if aboutReactions(r) {
		return s.reactionsChanged(ctx, r)
	}
	if err := s.toolReadings(ctx, r); err != nil {
		return err
	}
	if r.Link != "" && !notify.ValidLink(r.Link) {
		r.Link = "" // refused: the push opens the inbox
	}
	recipients, err := s.recipients(ctx, r)
	if err == nil {
		recipients, err = s.reachable(ctx, r, recipients)
	}
	if err != nil || len(recipients) == 0 {
		return err
	}
	list, err := s.notifications(ctx, r, recipients)
	if err != nil {
		return err
	}
	err = notify.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		for _, n := range list {
			if err := insert(ctx, tx, n); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	// Every kept one reading may mark, stored now or unread by an earlier
	// attempt whose check after the commit failed (the relay delivers
	// again): one stored read now is no news to MarkSeen.
	kept := slices.DeleteFunc(list, func(n notify.Notification) bool {
		return !n.Source.Kept() || !n.SeenBy(seenAt(n))
	})
	return s.readMeanwhile(ctx, r, kept)
}

// notifications are the request's notifications for the recipients: silenced
// as their settings say, read when they read the message already.
func (s *Service) notifications(ctx context.Context, r notify.Request, recipients []notify.Recipient) ([]notify.Notification, error) {
	ids := userIDs(recipients)
	settings, err := s.kernel.Store().SettingsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	channel := map[uuid.UUID]notify.ChannelSettings{}
	if r.ChannelID != (uuid.UUID{}) {
		if channel, err = s.kernel.Store().ChannelSettingsOf(ctx, r.ChannelID, ids); err != nil {
			return nil, err
		}
	}
	read, err := s.readStates(ctx, r, ids)
	if err != nil {
		return nil, err
	}
	now := s.kernel.Now()
	list := make([]notify.Notification, len(recipients))
	for i, rc := range recipients {
		list[i] = notification(r, rc, now)
		list[i].Silenced = silence(notify.SettingsFor(settings, rc.UserID), channel[rc.UserID], r.Asked, now)
		if read[rc.UserID] && list[i].SeenBy(seenAt(list[i])) {
			list[i].ReadAt = &now
		}
	}
	return list, nil
}

// readMeanwhile marks read the request's notifications whose message the
// person read while they were stored, or before an earlier attempt's
// notification stayed unread. Chat moves a read position and
// writes its Seen in one transaction; with several relays (several api
// replicas) that Seen may be delivered after readUpTo asked and before
// the notifications were committed, and find nothing. Asking chat again
// after the commit closes the gap: a Seen delivered before the commit
// means a position this question sees.
func (s *Service) readMeanwhile(ctx context.Context, r notify.Request, unread []notify.Notification) error {
	if len(unread) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(unread))
	for i, n := range unread {
		ids[i] = n.RecipientID
	}
	read, err := s.readStates(ctx, r, ids)
	if err != nil {
		return err
	}
	for _, n := range unread {
		if read[n.RecipientID] {
			if err := s.seen(ctx, seenAt(n)); err != nil {
				return err
			}
		}
	}
	return nil
}

// seenAt is n's recipient reading n's message, as chat says they did
// (Conversations.ReadStates), so with no bound in time.
func seenAt(n notify.Notification) notify.Seen {
	return notify.Seen{UserID: n.RecipientID, ChannelID: n.ChannelID, ThreadRootID: n.ThreadRootID, UpTo: n.MessageID}
}

// readStates is which recipients read the request's message: the
// conversation open in front of someone moves their read position as the
// message arrives, or marks it again as an answer closes, which may be
// before this request is delivered, so a notification about a message
// they read already starts read, as MarkSeen would have made it (no
// toast, no push). Nothing for a request about no message.
func (s *Service) readStates(ctx context.Context, r notify.Request, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	if r.MessageID == (uuid.UUID{}) || r.ChannelID == (uuid.UUID{}) {
		return nil, nil
	}
	read, err := s.kernel.Conversations().ReadStates(ctx, r.ChannelID, r.ThreadRootID, r.MessageID, ids)
	if errors.Is(err, notify.ErrNotFound) {
		return nil, nil
	}
	return read, err
}

// insert stores n and tells its recipient, unless the request reached
// them before. A direct message or a thread reply is not stored
// (Source.Kept): unless read already, it only alerts; a request delivered
// again alerts again, and web push sends each message once.
func insert(ctx context.Context, tx Store, n notify.Notification) error {
	if !n.Source.Kept() {
		if !n.Unread() {
			return nil
		}
		return tx.Emit(ctx, notify.Alerted(n))
	}
	inserted, err := tx.InsertNotification(ctx, n)
	if err != nil || !inserted {
		return err
	}
	ev := notify.UserEvent(notify.NotificationCreated, n.RecipientID)
	ev.NotificationID = n.ID
	return tx.Emit(ctx, ev)
}

func notification(r notify.Request, rc notify.Recipient, now time.Time) notify.Notification {
	return notify.Notification{
		ID: uuid.NewV7(), RecipientID: rc.UserID, RequestID: r.ID, Source: rc.Source, ChannelID: r.ChannelID,
		MessageID: r.MessageID, ThreadRootID: r.ThreadRootID, ActorID: r.ActorID, CreatedAt: now, Answer: r.Answer,
		Subject: r.Subject, Line: r.Line, Asked: r.Asked, Link: r.Link, Removed: r.Removed, Priority: r.Priority, NewsAt: r.NewsAt,
	}
}

// recipients are the people the request names, each once for the first
// naming, then the keyword matches among the others; never the actor.
func (s *Service) recipients(ctx context.Context, r notify.Request) ([]notify.Recipient, error) {
	named := named(r)
	if !r.Keywords {
		return named, nil
	}
	matched, err := s.keywordMatches(ctx, r, named)
	return append(named, matched...), err
}

func named(r notify.Request) []notify.Recipient {
	var out []notify.Recipient
	for _, rc := range r.Recipients {
		if rc.Source.Valid() && rc.UserID != (uuid.UUID{}) && rc.UserID != r.ActorID && !includes(out, rc.UserID) && !slices.Contains(r.Skip, rc.UserID) {
			out = append(out, rc)
		}
	}
	return out
}

func includes(list []notify.Recipient, userID uuid.UUID) bool {
	return slices.ContainsFunc(list, func(rc notify.Recipient) bool { return rc.UserID == userID })
}

// silence is why a notification stays quiet for a person: a muted
// conversation or a level of nothing (neither holds back what the person
// asked for), else do not disturb.
func silence(st notify.Settings, c notify.ChannelSettings, asked bool, now time.Time) notify.Silence {
	if !asked {
		if c.Muted {
			return notify.SilencedByMute
		}
		if cmp.Or(c.Level, st.Level) == notify.LevelNothing {
			return notify.SilencedByLevel
		}
	}
	if st.QuietAt(now, st.Location()) != "" {
		return notify.SilencedByDND
	}
	return ""
}

// seen marks read what the person saw by reading a conversation. Every
// reading sends a Seen, and most find nothing unread: those cost one
// lookup instead of a transaction, which costs the relay about 1 ms;
// readings are half of its entries. Then the alerts on the person's other
// devices hear of it.
func (s *Service) seen(ctx context.Context, seen notify.Seen) error {
	if err := s.markSeen(ctx, seen); err != nil {
		return err
	}
	return s.kernel.Delivery().Read(ctx, seen)
}

func (s *Service) markSeen(ctx context.Context, seen notify.Seen) error {
	where := notify.Filter{ChannelID: seen.ChannelID}
	if seen.ThreadRootID != (uuid.UUID{}) {
		where = notify.Filter{ThreadRootID: seen.ThreadRootID}
	}
	if unread, err := s.store.HasUnread(ctx, seen.UserID, where); err != nil || !unread {
		return err
	}
	return notify.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		n, err := tx.MarkSeen(ctx, seen, s.kernel.Now())
		if err != nil || n == 0 {
			return err
		}
		return tx.Emit(ctx, notify.UserEvent(notify.NotificationsRead, seen.UserID))
	})
}

// gone marks read the notifications that lead nowhere any more and tells
// each person whose list changed.
func (s *Service) gone(ctx context.Context, g notify.Gone) error {
	if g.MessageID == (uuid.UUID{}) && (g.UserID == (uuid.UUID{}) || g.ChannelID == (uuid.UUID{}) && g.RequestID == (uuid.UUID{})) {
		return nil
	}
	return notify.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		people, err := tx.MarkGone(ctx, g, s.kernel.Now())
		if err != nil {
			return err
		}
		for _, id := range people {
			if err := tx.Emit(ctx, notify.UserEvent(notify.NotificationsRead, id)); err != nil {
				return err
			}
		}
		return nil
	})
}

// reachable keeps the recipients who may hear of the request now (Told):
// membership and accounts can change between the change and its
// delivery, so whoever left, was removed or was disabled meanwhile is
// dropped, whatever the source.
func (s *Service) reachable(ctx context.Context, r notify.Request, recipients []notify.Recipient) ([]notify.Recipient, error) {
	if len(recipients) == 0 {
		return nil, nil
	}
	if aboutMessage(r.ChannelID, r.MessageID, r.Removed) {
		// One lookup for a message's many recipients.
		ok, err := s.kernel.Conversations().Reachable(ctx, r.ChannelID, userIDs(recipients))
		if err != nil {
			return nil, err
		}
		return slices.DeleteFunc(recipients, func(rc notify.Recipient) bool { return !slices.Contains(ok, rc.UserID) }), nil
	}
	var out []notify.Recipient
	for _, rc := range recipients {
		ok, err := s.told(ctx, rc.UserID, r.ChannelID, r.MessageID, r.Removed)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, rc)
		}
	}
	return out, nil
}

// Told reports whether the person may still hear of n: membership and
// accounts change after a notification, as between a request and its
// delivery (reachable). It checks no caller.
func (s *Service) Told(ctx context.Context, n notify.Notification) (bool, error) {
	return s.told(ctx, n.RecipientID, n.ChannelID, n.MessageID, n.Removed)
}

// told is who hears of a notification, an enabled account in each case:
// of a message, a member of its conversation; of a conversation without
// a message (an observer paused), one who may read it, member or not; of
// their own removal from a conversation (Request.Removed) or of none, the
// person the producer chose.
func (s *Service) told(ctx context.Context, userID, channelID, messageID uuid.UUID, removed bool) (bool, error) {
	conversations := s.kernel.Conversations()
	if !aboutMessage(channelID, messageID, removed) {
		ok, err := conversations.Reachable(ctx, uuid.UUID{}, []uuid.UUID{userID})
		if err != nil || len(ok) == 0 || channelID == (uuid.UUID{}) || removed {
			return len(ok) == 1, err
		}
		switch err := conversations.Readable(ctx, userID, channelID); {
		case err == nil:
			return true, nil
		case errors.Is(err, notify.ErrNotFound):
			return false, nil
		default:
			return false, err
		}
	}
	ok, err := conversations.Reachable(ctx, channelID, []uuid.UUID{userID})
	return len(ok) == 1, err
}

// aboutMessage reports whether a notification is about a message of a
// conversation, which its members hear of.
func aboutMessage(channelID, messageID uuid.UUID, removed bool) bool {
	return channelID != (uuid.UUID{}) && messageID != (uuid.UUID{}) && !removed
}

func userIDs(recipients []notify.Recipient) []uuid.UUID {
	ids := make([]uuid.UUID, len(recipients))
	for i, rc := range recipients {
		ids[i] = rc.UserID
	}
	return ids
}

// toolReadings tells identity of a posted message (docs/explanation/mcp-oauth.md): its direct
// and mentioned recipients may be the author's own connected tool, which
// then reads for its owner in the conversation, and its author may be a
// tool that answered. Identity decides; only the owner's own message to
// their tool opens anything.
func (s *Service) toolReadings(ctx context.Context, r notify.Request) error {
	readings := s.kernel.ToolReadings()
	if readings == nil || r.MessageID == (uuid.UUID{}) || r.ActorID == (uuid.UUID{}) {
		return nil
	}
	for _, rec := range r.Recipients {
		if rec.UserID == r.ActorID || (rec.Source != notify.SourceDirect && rec.Source != notify.SourceMention) {
			continue
		}
		if err := readings.Mentioned(ctx, r.ActorID, rec.UserID, r.ChannelID, r.MessageID); err != nil {
			return fmt.Errorf("tool reading: %w", err)
		}
	}
	if !r.Keywords { // the post's own request, once per message; a mention's is another
		return nil
	}
	if err := readings.Answered(ctx, r.ActorID, r.ChannelID); err != nil {
		return fmt.Errorf("tool answered: %w", err)
	}
	return nil
}
