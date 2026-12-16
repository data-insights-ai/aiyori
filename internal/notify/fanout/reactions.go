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
	// quiet: the conversation is muted or the choice is off, so no
	// reaction is news.
	quiet bool
}

// reactionsChanged brings the author's one entry about their message in
// line with its reactions now, as chat holds them, rather than with the
// change the request tells of: so a request delivered again, or after a
// later one, changes nothing. A reaction newer than the entry knows makes
// it news again, unread; one taken back changes only what it shows; and
// with no reaction left that counts, the entry goes. A muted
// conversation or the choice off makes no news.
func (s *Service) reactionsChanged(ctx context.Context, r notify.Request) error {
	author := r.Recipients[0].UserID
	if author == r.ActorID {
		return nil // one's own reaction never counts
	}
	ok, err := s.told(ctx, author, r.ChannelID, r.MessageID, false)
	if err != nil || !ok {
		return err
	}
	now, err := s.reactionsNow(ctx, r, author)
	if err != nil {
		return err
	}
	return notify.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		n, err := tx.RequestNotification(ctx, author, notify.ReactionRequestID(r.MessageID, author))
		switch {
		case errors.Is(err, notify.ErrNotFound):
			if len(now.counted) == 0 || now.quiet {
				return nil
			}
			return s.reactionNews(ctx, tx, r, now, nil)
		case err != nil:
			return err
		case len(now.counted) == 0:
			if err := tx.DeleteNotification(ctx, n.ID); err != nil {
				return err
			}
		case !now.quiet && notify.Newest(now.counted).At.After(n.NewsAt):
			return s.reactionNews(ctx, tx, r, now, &n)
		}
		return tx.Emit(ctx, notify.UserEvent(notify.NotificationChanged, author))
	})
}

// reactionsNow reads the author's settings and the message's reactions.
func (s *Service) reactionsNow(ctx context.Context, r notify.Request, author uuid.UUID) (reactions, error) {
	st, err := s.kernel.SettingsOf(ctx, author)
	if err != nil {
		return reactions{}, err
	}
	overrides, err := s.kernel.Store().ChannelSettingsOf(ctx, r.ChannelID, []uuid.UUID{author})
	if err != nil {
		return reactions{}, err
	}
	all, err := s.kernel.Conversations().Reactions(ctx, author, []notify.MessageIn{{ChannelID: r.ChannelID, MessageID: r.MessageID}})
	if err != nil && !errors.Is(err, notify.ErrNotFound) {
		return reactions{}, err
	}
	return reactions{
		author: author, settings: st, counted: notify.Counted(all[r.MessageID], st),
		quiet: st.Reactions == notify.ReactionsOff || overrides[author].Muted,
	}, nil
}

// reactionNews stores the entry, or renews the one there is (before), as
// unread news of the latest reaction, and tells its recipient, which web
// push hears. Only do not disturb silences it: the choice, not the
// level, says how much reactions tell.
func (s *Service) reactionNews(ctx context.Context, tx Store, r notify.Request, now reactions, before *notify.Notification) error {
	at, newest := s.kernel.Now(), notify.Newest(now.counted)
	news := notify.Notification{
		ID: uuid.NewV7(), RecipientID: now.author, RequestID: notify.ReactionRequestID(r.MessageID, now.author), Source: notify.SourceReaction,
		ChannelID: r.ChannelID, MessageID: r.MessageID, ThreadRootID: r.ThreadRootID, ActorID: newest.UserID, CreatedAt: at, NewsAt: newest.At,
	}
	if now.settings.QuietAt(at, now.settings.Location()) != "" {
		news.Silenced = notify.SilencedByDND
	}
	if before != nil {
		news.ID = before.ID
		if err := tx.Renew(ctx, news); err != nil {
			return err
		}
	} else if inserted, err := tx.InsertNotification(ctx, news); err != nil || !inserted {
		return err
	}
	ev := notify.UserEvent(notify.NotificationCreated, now.author)
	ev.NotificationID = news.ID
	return tx.Emit(ctx, ev)
}
