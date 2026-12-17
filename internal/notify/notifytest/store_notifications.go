// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notifytest

import (
	"cmp"
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// InsertNotification implements notify.Store.
func (s *Store) InsertNotification(_ context.Context, n notify.Notification) (bool, error) {
	defer s.lock()()
	for _, other := range s.data.notifications {
		if other.RecipientID == n.RecipientID && other.RequestID == n.RequestID {
			return false, nil
		}
	}
	s.data.notifications[n.ID] = n
	return true, nil
}

// Notification implements notify.Store.
func (s *Store) Notification(_ context.Context, id uuid.UUID) (notify.Notification, error) {
	defer s.lock()()
	n, ok := s.data.notifications[id]
	if !ok {
		return notify.Notification{}, notify.ErrNotFound
	}
	return n, nil
}

// Notifications implements notify.Store.
func (s *Store) Notifications(_ context.Context, recipientID, before uuid.UUID, unreadOnly bool, limit int) ([]notify.Notification, error) {
	defer s.lock()()
	out := s.matching(func(n notify.Notification) bool {
		return n.RecipientID == recipientID && n.ID.Compare(before) < 0 && (!unreadOnly || n.Unread())
	})
	slices.SortFunc(out, func(a, b notify.Notification) int { return b.ID.Compare(a.ID) })
	return out[:min(limit, len(out))], nil
}

// UnreadCount implements notify.Store.
func (s *Store) UnreadCount(_ context.Context, recipientID uuid.UUID) (int, error) {
	defer s.lock()()
	return min(100, len(s.matching(func(n notify.Notification) bool {
		return n.RecipientID == recipientID && n.Unread() && n.Source != notify.SourceReaction
	}))), nil
}

// MarkRead implements notify.Store.
func (s *Store) MarkRead(_ context.Context, recipientID, id uuid.UUID, at time.Time) error {
	defer s.lock()()
	n, ok := s.data.notifications[id]
	if !ok || n.RecipientID != recipientID {
		return notify.ErrNotFound
	}
	if n.ReadAt == nil {
		n.ReadAt = &at
		s.data.notifications[id] = n
	}
	return nil
}

// MarkAllRead implements notify.Store.
func (s *Store) MarkAllRead(_ context.Context, recipientID uuid.UUID, f notify.Filter, at time.Time) (int, error) {
	defer s.lock()()
	return s.markRead(func(n notify.Notification) bool {
		return n.RecipientID == recipientID && matches(f.ChannelID, n.ChannelID) && matches(f.ThreadRootID, n.ThreadRootID) &&
			(f == notify.Filter{} || n.Source != notify.SourceReaction)
	}, at), nil
}

// HasUnread implements fanout.Store.
func (s *Store) HasUnread(_ context.Context, recipientID uuid.UUID, f notify.Filter) (bool, error) {
	defer s.lock()()
	return len(s.matching(func(n notify.Notification) bool {
		return n.Unread() && n.RecipientID == recipientID && matches(f.ChannelID, n.ChannelID) && matches(f.ThreadRootID, n.ThreadRootID)
	})) > 0, nil
}

// MarkSeen implements notify.Store: a reading that names no time of its
// own was at at, as the postgres store compares an answer's news.
func (s *Store) MarkSeen(_ context.Context, seen notify.Seen, at time.Time) (int, error) {
	defer s.lock()()
	seen.At = cmp.Or(seen.At, at)
	return s.markRead(func(n notify.Notification) bool { return n.SeenBy(seen) }, at), nil
}

func matches(filter, id uuid.UUID) bool { return filter == (uuid.UUID{}) || filter == id }

func (s *Store) matching(keep func(notify.Notification) bool) []notify.Notification {
	var out []notify.Notification
	for _, n := range s.data.notifications {
		if keep(n) {
			out = append(out, n)
		}
	}
	return out
}

func (s *Store) markRead(keep func(notify.Notification) bool, at time.Time) int {
	marked := 0
	for _, n := range s.matching(func(n notify.Notification) bool { return n.Unread() && keep(n) }) {
		n.ReadAt = &at
		s.data.notifications[n.ID] = n
		marked++
	}
	return marked
}

// MarkGone implements notify.Store: the recipients by id.
func (s *Store) MarkGone(_ context.Context, g notify.Gone, at time.Time) ([]uuid.UUID, error) {
	defer s.lock()()
	var people []uuid.UUID
	for _, n := range s.matching(func(n notify.Notification) bool { return n.Unread() && g.Ends(n) }) {
		n.ReadAt = &at
		s.data.notifications[n.ID] = n
		if !slices.Contains(people, n.RecipientID) {
			people = append(people, n.RecipientID)
		}
	}
	slices.SortFunc(people, uuid.UUID.Compare)
	return people, nil
}

// Prune implements notify.Store.
func (s *Store) Prune(_ context.Context, readBefore, createdBefore time.Time, limit int) (int, error) {
	defer s.lock()()
	removed := 0
	for id, n := range s.data.notifications {
		if removed == limit {
			break
		}
		if n.CreatedAt.Before(createdBefore) || (n.ReadAt != nil && n.ReadAt.Before(readBefore)) {
			delete(s.data.notifications, id)
			removed++
		}
	}
	return removed, nil
}

// All returns every stored notification, oldest first.
func (s *Store) All() []notify.Notification {
	defer s.lock()()
	out := s.matching(func(notify.Notification) bool { return true })
	slices.SortFunc(out, func(a, b notify.Notification) int { return a.ID.Compare(b.ID) })
	return out
}

// PruneChannel implements notify.Store.
func (s *Store) PruneChannel(_ context.Context, channelID uuid.UUID, before time.Time, limit int) (int, error) {
	defer s.lock()()
	removed := 0
	for id, n := range s.data.notifications {
		if removed < limit && n.ChannelID == channelID && n.CreatedAt.Before(before) {
			delete(s.data.notifications, id)
			removed++
		}
	}
	return removed, nil
}

// EraseRecipient implements notify.Store.
func (s *Store) EraseRecipient(_ context.Context, userID uuid.UUID) error {
	defer s.lock()()
	for id, n := range s.data.notifications {
		if n.RecipientID == userID {
			delete(s.data.notifications, id)
		}
	}
	delete(s.data.settings, userID)
	for key := range s.data.channels {
		if key[0] == userID {
			delete(s.data.channels, key)
		}
	}
	return nil
}

// RequestNotification implements fanout.Store.
func (s *Store) RequestNotification(_ context.Context, recipientID, requestID uuid.UUID) (notify.Notification, error) {
	defer s.lock()()
	for _, n := range s.data.notifications {
		if n.RecipientID == recipientID && n.RequestID == requestID {
			return n, nil
		}
	}
	return notify.Notification{}, notify.ErrNotFound
}

// LockRequest implements fanout.Store: every transaction of the fake
// runs alone, so there is nothing to lock.
func (s *Store) LockRequest(context.Context, uuid.UUID) error {
	if !s.inTx {
		return moduletest.ErrOutsideTx
	}
	return nil
}

// SetActor implements fanout.Store.
func (s *Store) SetActor(_ context.Context, id, actorID uuid.UUID) error {
	defer s.lock()()
	if n, ok := s.data.notifications[id]; ok {
		n.ActorID = actorID
		s.data.notifications[id] = n
	}
	return nil
}

// UnreadOf implements inbox.Store.
func (s *Store) UnreadOf(_ context.Context, recipientID uuid.UUID, reactions bool, limit int) ([]notify.Notification, error) {
	defer s.lock()()
	out := s.matching(func(n notify.Notification) bool {
		return n.RecipientID == recipientID && n.Unread() && (n.Source == notify.SourceReaction) == reactions
	})
	slices.SortFunc(out, func(a, b notify.Notification) int { return b.ID.Compare(a.ID) })
	return out[:min(limit, len(out))], nil
}

// DeleteReactionEntries implements preferences.Store.
func (s *Store) DeleteReactionEntries(_ context.Context, userID, channelID uuid.UUID) (int, error) {
	defer s.lock()()
	deleted := 0
	for id, n := range s.data.notifications {
		if n.RecipientID == userID && n.Source == notify.SourceReaction && matches(channelID, n.ChannelID) {
			delete(s.data.notifications, id)
			deleted++
		}
	}
	return deleted, nil
}

// DeleteNotification implements fanout.Store.
func (s *Store) DeleteNotification(_ context.Context, id uuid.UUID) error {
	defer s.lock()()
	delete(s.data.notifications, id)
	return nil
}
