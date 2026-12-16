// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package fanout

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
)

// aboutReactions reports whether r is chat's word that the reactions to
// a message changed (notify.SourceReaction): one recipient, its author.
func aboutReactions(r notify.Request) bool {
	return len(r.Recipients) == 1 && r.Recipients[0].Source == notify.SourceReaction
}

// reactions is what decides the author's entry about their message now.
type reactions struct {
	author   uuid.UUID
	settings notify.Settings
	// counted are the reactions the entry is made of (notify.Counted).
	counted []notify.Reaction
	// quiet: the conversation is muted or the choice is off, so the
	// reactions tell nothing; changing either deletes the entries there
	// are (preferences).
	quiet bool
}

// reactionsChanged brings the author's one entry about their message in
// line with its reactions now, as chat holds them, rather than with the
// change the request tells of: so a request delivered again, or after a
// later one, changes nothing. A reaction newer than the entry knows makes
// it news again, unread; one taken back changes only what it shows; and
// with no reaction left that counts, or once the author may no longer
// hear of the conversation, the entry goes.
//
// Requests of one message may be delivered at once by two replicas, so
// the transaction locks the entry's request id before it reads the
// reactions: the later delivery reads what the earlier one had not seen
// yet, and a reaction taken back and given again never ends with no
// entry.
func (s *Service) reactionsChanged(ctx context.Context, r notify.Request) error {
	author := r.Recipients[0].UserID
	if author == r.ActorID {
		return nil // one's own reaction never counts
	}
	id := notify.ReactionRequestID(r.MessageID, author)
	return notify.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if err := tx.LockRequest(ctx, id); err != nil {
			return err
		}
		n, err := tx.RequestNotification(ctx, author, id)
		found := err == nil
		if err != nil && !errors.Is(err, notify.ErrNotFound) {
			return err
		}
		ok, err := s.told(ctx, author, r.ChannelID, r.MessageID, false)
		if err != nil {
			return err
		}
		if !ok {
			return s.endReactions(ctx, tx, n, found)
		}
		now, err := s.reactionsNow(ctx, tx, r, author)
		switch {
		case err != nil || now.quiet:
			return err
		case len(now.counted) == 0:
			return s.endReactions(ctx, tx, n, found)
		case !found || notify.Newest(now.counted).At.After(n.NewsAt):
			return s.reactionNews(ctx, tx, r, now, n, found)
		}
		// One taken back: the entry names the latest who still counts.
		if latest := notify.Newest(now.counted).UserID; latest != n.ActorID {
			if err := tx.SetActor(ctx, n.ID, latest); err != nil {
				return err
			}
		}
		return tx.Emit(ctx, notify.UserEvent(notify.NotificationChanged, author))
	})
}

// endReactions deletes the entry, if there is one, and tells its
// recipient's lists.
func (s *Service) endReactions(ctx context.Context, tx Store, n notify.Notification, found bool) error {
	if !found {
		return nil
	}
	if err := tx.DeleteNotification(ctx, n.ID); err != nil {
		return err
	}
	return tx.Emit(ctx, notify.UserEvent(notify.NotificationChanged, n.RecipientID))
}

// reactionsNow reads the author's settings in the transaction and the
// message's reactions.
func (s *Service) reactionsNow(ctx context.Context, tx Store, r notify.Request, author uuid.UUID) (reactions, error) {
	all, err := tx.SettingsOf(ctx, []uuid.UUID{author})
	if err != nil {
		return reactions{}, err
	}
	st := notify.SettingsFor(all, author)
	overrides, err := tx.ChannelSettingsOf(ctx, r.ChannelID, []uuid.UUID{author})
	if err != nil {
		return reactions{}, err
	}
	given, err := s.kernel.Conversations().Reactions(ctx, author, []notify.MessageIn{{ChannelID: r.ChannelID, MessageID: r.MessageID}})
	if err != nil && !errors.Is(err, notify.ErrNotFound) {
		return reactions{}, err
	}
	return reactions{
		author: author, settings: st, counted: notify.Counted(given[r.MessageID], st),
		quiet: st.Reactions == notify.ReactionsOff || overrides[author].Muted,
	}, nil
}

// reactionNews stores the entry as unread news of the latest reaction and
// tells its recipient, which web push hears. One there was (found) is
// replaced by it under a new id, which orders it by the time it became
// news, so it comes to the top of the person's list. Only do not disturb
// silences it: the choice, not the level, says how much reactions tell.
func (s *Service) reactionNews(ctx context.Context, tx Store, r notify.Request, now reactions, before notify.Notification, found bool) error {
	at, newest := s.kernel.Now(), notify.Newest(now.counted)
	news := notify.Notification{
		ID: uuid.NewV7(), RecipientID: now.author, RequestID: notify.ReactionRequestID(r.MessageID, now.author), Source: notify.SourceReaction,
		ChannelID: r.ChannelID, MessageID: r.MessageID, ThreadRootID: r.ThreadRootID, ActorID: newest.UserID, CreatedAt: at, NewsAt: newest.At,
	}
	if now.settings.QuietAt(at, now.settings.Location()) != "" {
		news.Silenced = notify.SilencedByDND
	}
	if found {
		if err := tx.DeleteNotification(ctx, before.ID); err != nil {
			return err
		}
	}
	if inserted, err := tx.InsertNotification(ctx, news); err != nil || !inserted {
		return err
	}
	ev := notify.UserEvent(notify.NotificationCreated, now.author)
	ev.NotificationID = news.ID
	return tx.Emit(ctx, ev)
}
