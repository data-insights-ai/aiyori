// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/postgres/gen"
)

func toNotification(r gen.NotifyNotification) (notify.Notification, error) {
	n := notify.Notification{
		ID: r.ID, RecipientID: r.RecipientID, RequestID: r.RequestID, Source: notify.Source(r.Source),
		ChannelID: maybe.Value(r.ChannelID), MessageID: maybe.Value(r.MessageID), ThreadRootID: maybe.Value(r.ThreadRootID), ActorID: maybe.Value(r.ActorID),
		CreatedAt: r.CreatedAt, ReadAt: r.ReadAt, Silenced: notify.Silence(maybe.Value(r.SilencedBy)), Answer: notify.AnswerNews(maybe.Value(r.Answer)),
		Subject: notify.Subject{Kind: maybe.Value(r.SubjectKind), ID: maybe.Value(r.SubjectID)}, Asked: r.Asked, Link: maybe.Value(r.Link), Removed: r.Removed,
		Priority: notify.Priority(maybe.Value(r.Priority)), NewsAt: maybe.Value(r.NewsAt),
	}
	if r.Line == nil {
		return n, nil
	}
	if err := json.Unmarshal(r.Line, &n.Line); err != nil {
		return notify.Notification{}, fmt.Errorf("decode the line of notification %s: %w", r.ID, err)
	}
	return n, nil
}

// InsertNotification implements notify.Store.
func (s *Store) InsertNotification(ctx context.Context, n notify.Notification) (bool, error) {
	var line []byte
	if len(n.Line) > 0 {
		var err error
		if line, err = json.Marshal(n.Line, json.Deterministic(true)); err != nil {
			return false, err
		}
	}
	rows, err := s.q(ctx).InsertNotification(ctx, gen.InsertNotificationParams{
		ID: n.ID, RecipientID: n.RecipientID, RequestID: n.RequestID, Source: string(n.Source),
		ChannelID: nullable(n.ChannelID), MessageID: nullable(n.MessageID), ThreadRootID: nullable(n.ThreadRootID),
		ActorID: nullable(n.ActorID), CreatedAt: n.CreatedAt, ReadAt: n.ReadAt, SilencedBy: text(n.Silenced), Answer: text(n.Answer),
		SubjectKind: text(n.Subject.Kind), SubjectID: nullable(n.Subject.ID), Line: line, Asked: n.Asked, Link: text(n.Link), Removed: n.Removed,
		Priority: text(n.Priority), NewsAt: optionalTime(n.NewsAt),
	})
	return rows == 1, err
}

// Notification implements notify.Store.
func (s *Store) Notification(ctx context.Context, id uuid.UUID) (notify.Notification, error) {
	r, err := s.q(ctx).Notification(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return notify.Notification{}, notify.ErrNotFound
	}
	if err != nil {
		return notify.Notification{}, err
	}
	return toNotification(r)
}

// Notifications implements notify.Store.
func (s *Store) Notifications(ctx context.Context, recipientID, before uuid.UUID, unreadOnly bool, limit int) ([]notify.Notification, error) {
	rows, err := s.q(ctx).Notifications(ctx, gen.NotificationsParams{
		RecipientID: recipientID, ID: before, UnreadOnly: unreadOnly, Limit: safecast.IntToInt32(min(limit, 1000)),
	})
	if err != nil {
		return nil, err
	}
	out := make([]notify.Notification, len(rows))
	for i, r := range rows {
		if out[i], err = toNotification(r); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// UnreadCount implements notify.Store.
func (s *Store) UnreadCount(ctx context.Context, recipientID uuid.UUID) (int, error) {
	n, err := s.q(ctx).UnreadCount(ctx, recipientID)
	return int(n), err
}

// MarkRead implements notify.Store.
func (s *Store) MarkRead(ctx context.Context, recipientID, id uuid.UUID, at time.Time) error {
	rows, err := s.q(ctx).MarkNotificationRead(ctx, gen.MarkNotificationReadParams{ID: id, RecipientID: recipientID, At: at})
	if err == nil && rows == 0 {
		return notify.ErrNotFound
	}
	return err
}

// MarkAllRead implements notify.Store.
func (s *Store) MarkAllRead(ctx context.Context, recipientID uuid.UUID, f notify.Filter, at time.Time) (int, error) {
	rows, err := s.q(ctx).MarkNotificationsRead(ctx, gen.MarkNotificationsReadParams{
		RecipientID: recipientID, At: at, ChannelID: nullable(f.ChannelID), ThreadRootID: nullable(f.ThreadRootID),
	})
	return int(rows), err
}

// HasUnread implements fanout.Store.
func (s *Store) HasUnread(ctx context.Context, recipientID uuid.UUID, f notify.Filter) (bool, error) {
	return s.q(ctx).HasUnread(ctx, gen.HasUnreadParams{RecipientID: recipientID, ChannelID: nullable(f.ChannelID), ThreadRootID: nullable(f.ThreadRootID)})
}

// MarkGone implements notify.Store.
func (s *Store) MarkGone(ctx context.Context, g notify.Gone, at time.Time) ([]uuid.UUID, error) {
	var people []uuid.UUID
	var err error
	switch {
	case g.MessageID != (uuid.UUID{}):
		people, err = s.q(ctx).MarkMessageGone(ctx, gen.MarkMessageGoneParams{At: at, MessageID: g.MessageID})
	case g.RequestID != (uuid.UUID{}):
		people, err = s.q(ctx).MarkRequestGone(ctx, gen.MarkRequestGoneParams{At: at, RecipientID: g.UserID, RequestID: g.RequestID})
	default:
		people, err = s.q(ctx).MarkConversationGone(ctx, gen.MarkConversationGoneParams{At: at, RecipientID: g.UserID, ChannelID: g.ChannelID})
	}
	slices.SortFunc(people, uuid.UUID.Compare)
	return slices.Compact(people), err
}

// Prune implements notify.Store.
func (s *Store) Prune(ctx context.Context, readBefore, createdBefore time.Time, limit int) (int, error) {
	rows, err := s.q(ctx).Prune(ctx, gen.PruneParams{ReadBefore: readBefore, CreatedBefore: createdBefore, Batch: int64(limit)})
	return int(rows), err
}

// MarkSeen implements notify.Store.
func (s *Store) MarkSeen(ctx context.Context, seen notify.Seen, at time.Time) (int, error) {
	if seen.ThreadRootID != (uuid.UUID{}) {
		rows, err := s.q(ctx).MarkThreadSeen(ctx, gen.MarkThreadSeenParams{
			RecipientID: seen.UserID, ThreadRootID: seen.ThreadRootID, UpTo: seen.UpTo, At: at, SeenAt: cmp.Or(seen.At, at),
		})
		return int(rows), err
	}
	rows, err := s.q(ctx).MarkSeen(ctx, gen.MarkSeenParams{
		RecipientID: seen.UserID, ChannelID: seen.ChannelID, UpTo: seen.UpTo, At: at, SeenAt: cmp.Or(seen.At, at),
	})
	return int(rows), err
}

// RequestNotification implements fanout.Store.
func (s *Store) RequestNotification(ctx context.Context, recipientID, requestID uuid.UUID) (notify.Notification, error) {
	r, err := s.q(ctx).RequestNotification(ctx, gen.RequestNotificationParams{RecipientID: recipientID, RequestID: requestID})
	if errors.Is(err, pgx.ErrNoRows) {
		return notify.Notification{}, notify.ErrNotFound
	}
	if err != nil {
		return notify.Notification{}, err
	}
	return toNotification(r)
}

// LockRequest implements fanout.Store.
func (s *Store) LockRequest(ctx context.Context, requestID uuid.UUID) error {
	return s.q(ctx).LockRequest(ctx, requestID)
}

// SetActor implements fanout.Store.
func (s *Store) SetActor(ctx context.Context, id, actorID uuid.UUID) error {
	return s.q(ctx).SetNotificationActor(ctx, gen.SetNotificationActorParams{ID: id, ActorID: nullable(actorID)})
}

// UnreadOf implements inbox.Store.
func (s *Store) UnreadOf(ctx context.Context, recipientID uuid.UUID, reactions bool, limit int) ([]notify.Notification, error) {
	rows, err := s.q(ctx).UnreadOf(ctx, gen.UnreadOfParams{RecipientID: recipientID, Reactions: reactions, Limit: safecast.IntToInt32(min(limit, 1000))})
	if err != nil {
		return nil, err
	}
	out := make([]notify.Notification, len(rows))
	for i, r := range rows {
		if out[i], err = toNotification(r); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// DeleteReactionEntries implements preferences.Store.
func (s *Store) DeleteReactionEntries(ctx context.Context, userID, channelID uuid.UUID) (int, error) {
	n, err := s.q(ctx).DeleteReactionEntries(ctx, gen.DeleteReactionEntriesParams{RecipientID: userID, ChannelID: nullable(channelID)})
	return int(n), err
}

// DeleteNotification implements fanout.Store.
func (s *Store) DeleteNotification(ctx context.Context, id uuid.UUID) error {
	return s.q(ctx).DeleteNotification(ctx, id)
}
