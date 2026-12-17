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

// Closed writes chat.PollClosed for the poll of m in the transaction that
// closes its form, once: a poll closed again, or a message that is no
// poll, adds nothing.
func Closed(ctx context.Context, tx Closing, events *chat.Events, m chat.Message, at time.Time) error {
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
	return nil
}

// Run is the api's poll round, every interval until ctx ends; several
// apis may run it at once, as each poll is settled under its lock.
func (s *Service) Run(logger *slog.Logger, interval time.Duration) func(context.Context) error {
	return func(ctx context.Context) error {
		tick := time.NewTicker(interval)
		defer tick.Stop()
		for {
			if _, err := s.Round(ctx); err != nil && ctx.Err() == nil {
				logger.LogAttrs(ctx, slog.LevelError, "poll round left polls unsettled", slog.Any("error", err))
			}
			select {
			case <-ctx.Done():
				return nil
			case <-tick.C:
			}
		}
	}
}

// Round closes the polls whose closesAt came and reminds those whose
// remindAt came, and returns how many it settled. A poll it cannot settle
// holds up no other: its error, which names it, joins the round's, and
// the round ends after that batch, as the poll comes back in the next.
// It checks no caller.
func (s *Service) Round(ctx context.Context) (int, error) {
	n := 0
	for {
		now := s.k.Now()
		due, err := s.store.DuePolls(ctx, now, roundBatch)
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
	return Closed(ctx, tx, events, m, now)
}

// remind asks notify to tell those who may vote on m and have not, once;
// notify holds each to their notification settings. A large
// conversation is told nothing (ADR 0032): one row per member.
func remind(ctx context.Context, tx Store, m chat.Message, i chat.Interaction) error {
	large, err := tx.Large(ctx, m.ChannelID)
	if err != nil || large {
		return err
	}
	people, err := tx.PollAbstainers(ctx, m.ID)
	if err != nil {
		return err
	}
	people = slices.DeleteFunc(people, func(id uuid.UUID) bool { return id == m.AuthorID || !i.May(id) })
	if len(people) == 0 {
		return nil
	}
	r := notify.Request{
		ID: notify.DerivedID(m.ID, "pollReminder", uuid.UUID{}), ChannelID: m.ChannelID, MessageID: m.ID,
		ThreadRootID: m.ThreadRootID, ActorID: m.AuthorID, Line: reminderLine,
	}
	for _, id := range people {
		r.Recipients = append(r.Recipients, notify.Recipient{UserID: id, Source: SourcePoll})
	}
	return tx.Notify(ctx, r)
}
