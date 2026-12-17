// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package polls

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// RoundInterval is how often the api's poll round looks for polls to
// close or remind; a poll closes at most this late, and takes no vote
// from its closesAt on all the same (chat.Poll.Due).
const RoundInterval = 30 * time.Second

// roundBatch bounds the polls one pass of the round reads.
const roundBatch = 100

// SourcePoll is the notification that a poll waits for the person's
// vote, at its remindAt.
const SourcePoll notify.Source = "poll"

// reminderLine is what a push of the reminder says.
var reminderLine = notify.Line{
	"en": "A poll in {place} waits for your vote",
	"de": "Eine Umfrage in {place} wartet auf Ihre Stimme",
	"es": "Una encuesta en {place} espera su voto",
}

// ReminderID is the notify request of the reminder of the poll of the
// message, which a vote or the closing settles.
func ReminderID(messageID uuid.UUID) uuid.UUID {
	return notify.DerivedID(messageID, "pollReminder", uuid.UUID{})
}

// Closed writes chat.PollClosed for the poll of m in the transaction that
// closes its form i, once, and settles its reminder for those who did not
// vote: a poll closed again, or a message that is no poll, adds nothing.
func Closed(ctx context.Context, tx Closing, events *chat.Events, m chat.Message, i chat.Interaction, at time.Time) error {
	p, err := tx.PollForUpdate(ctx, m.ID)
	if errors.Is(err, chat.ErrNotFound) {
		return nil
	}
	if err != nil || p.ClosedAt != nil {
		return err
	}
	if err := tx.MarkPollClosed(ctx, m.ID, at); err != nil {
		return err
	}
	events.Add(chat.MessageEvent(chat.PollClosed, m))
	if p.RemindedAt == nil {
		return nil
	}
	people, err := reminded(ctx, tx, m, i)
	if err != nil {
		return err
	}
	for _, id := range people {
		if err := settled(ctx, tx, m, id); err != nil {
			return err
		}
	}
	return nil
}

// Voted settles the reminder of the poll p of m for the voter, once it
// went.
func Voted(ctx context.Context, tx chat.Store, m chat.Message, p chat.Poll, voter uuid.UUID) error {
	if p.RemindedAt == nil {
		return nil
	}
	return settled(ctx, tx, m, voter)
}

// settled marks the person's reminder of the poll of m read: it waits for
// no vote any more.
func settled(ctx context.Context, tx interface {
	Notify(ctx context.Context, m notify.Message) error
}, m chat.Message, userID uuid.UUID,
) error {
	return tx.Notify(ctx, notify.Gone{UserID: userID, RequestID: ReminderID(m.ID), ChannelID: m.ChannelID})
}

// reminded are those the reminder of the poll of m is for: who may vote
// on its form i and has not, but its sender. A large conversation has
// none (ADR 0032): one row per member.
func reminded(ctx context.Context, tx Closing, m chat.Message, i chat.Interaction) ([]uuid.UUID, error) {
	large, err := tx.Large(ctx, m.ChannelID)
	if err != nil || large {
		return nil, err
	}
	people, err := tx.PollAbstainers(ctx, m.ID)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(people, func(id uuid.UUID) bool { return id == m.AuthorID || !i.May(id) }), nil
}

// catchUpEvery is how often the round looks for polls a release before
// polls closed as forms: that reads every open poll, and happens only
// around a rollback.
const catchUpEvery = time.Hour

// Run is the api's poll round, every interval until ctx ends, and its
// catch-up at the start and every catchUpEvery; several apis may run it
// at once, as each poll is settled under its lock.
func (s *Service) Run(logger *slog.Logger, interval time.Duration) func(context.Context) error {
	return func(ctx context.Context) error {
		tick := time.NewTicker(interval)
		defer tick.Stop()
		var caughtUp time.Time
		for {
			if s.k.Now().Sub(caughtUp) >= catchUpEvery {
				caughtUp = s.k.Now()
				s.log(ctx, logger, s.CatchUp)
			}
			s.log(ctx, logger, s.Round)
			select {
			case <-ctx.Done():
				return nil
			case <-tick.C:
			}
		}
	}
}

// log runs pass and logs the polls it left.
func (s *Service) log(ctx context.Context, logger *slog.Logger, pass func(context.Context) (int, error)) {
	if _, err := pass(ctx); err != nil && ctx.Err() == nil {
		logger.LogAttrs(ctx, slog.LevelError, "poll round left polls unsettled", slog.Any("error", err))
	}
}

// Round closes the polls whose closesAt came and reminds those whose
// remindAt came, and returns how many it settled. It checks no caller.
func (s *Service) Round(ctx context.Context) (int, error) {
	return s.settleAll(ctx, func(now time.Time) ([]uuid.UUID, error) { return s.store.DuePolls(ctx, now, roundBatch) })
}

// CatchUp tells poll.closed of the polls whose form a release before
// polls closed, once this release runs again, and returns how many. It
// checks no caller.
func (s *Service) CatchUp(ctx context.Context) (int, error) {
	return s.settleAll(ctx, func(time.Time) ([]uuid.UUID, error) { return s.store.PollsClosedAsForms(ctx, roundBatch) })
}

// settleAll settles the polls find lists, a batch at a time, and returns
// how many. A poll it cannot settle holds up no other: its error, which
// names it, joins the pass's, and the pass ends after that batch, as the
// poll comes back in the next.
func (s *Service) settleAll(ctx context.Context, find func(now time.Time) ([]uuid.UUID, error)) (int, error) {
	n := 0
	for {
		now := s.k.Now()
		due, err := find(now)
		if err != nil {
			return n, err
		}
		var failed []error
		for _, id := range due {
			if err := s.settle(ctx, id, now); err != nil {
				failed = append(failed, fmt.Errorf("poll %s: %w", id, err))
				continue
			}
			n++
		}
		if len(failed) > 0 || len(due) < roundBatch {
			return n, errors.Join(failed...)
		}
	}
}

// settle closes or reminds one poll, after locking it as an answer does:
// its message, its form, then the poll.
func (s *Service) settle(ctx context.Context, id uuid.UUID, now time.Time) error {
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		m, err := tx.MessageForUpdate(ctx, id)
		if err != nil {
			return err
		}
		i, err := tx.InteractionForUpdate(ctx, id)
		if err != nil {
			return err
		}
		p, err := tx.PollForUpdate(ctx, id)
		if err != nil || p.ClosedAt != nil {
			return err
		}
		switch {
		case m.Deleted():
			// Nothing is told of a deleted message; the poll stays shut.
			return tx.MarkPollClosed(ctx, id, now)
		case p.Due(now) || i.Closed():
			return closeDue(ctx, tx, events, m, i, now)
		case p.RemindAt != nil && !now.Before(*p.RemindAt) && p.RemindedAt == nil:
			if err := tx.MarkPollReminded(ctx, id, now); err != nil {
				return err
			}
			return remind(ctx, tx, m, i)
		}
		return nil
	})
}

// closeDue closes the form of m, unless a release that knows no polls
// closed it, and tells poll.closed.
func closeDue(ctx context.Context, tx Store, events *chat.Events, m chat.Message, i chat.Interaction, now time.Time) error {
	if !i.Closed() {
		i.ClosedAt, i.UpdatedAt = &now, now
		if err := tx.UpdateInteraction(ctx, i); err != nil {
			return err
		}
		events.Add(chat.InteractionEvent(chat.InteractionUpdated, m, uuid.UUID{}))
	}
	return Closed(ctx, tx, events, m, i, now)
}

// remind asks notify to tell those who may vote on m and have not, once;
// notify holds each to their notification settings.
func remind(ctx context.Context, tx Store, m chat.Message, i chat.Interaction) error {
	people, err := reminded(ctx, tx, m, i)
	if err != nil || len(people) == 0 {
		return err
	}
	r := notify.Request{
		ID: ReminderID(m.ID), ChannelID: m.ChannelID, MessageID: m.ID,
		ThreadRootID: m.ThreadRootID, ActorID: m.AuthorID, Line: reminderLine,
	}
	for _, id := range people {
		r.Recipients = append(r.Recipients, notify.Recipient{UserID: id, Source: SourcePoll})
	}
	return tx.Notify(ctx, r)
}
