// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answers

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// HoldAnswer holds an open answer for forID, the person it is for: its
// run is about to read their own data where others read (docs/explanation/assistants.md#who-pays), so
// from now on its assistant writes it no text (WriteAnswer refuses, and
// the database refuses the work role), and it reaches the conversation
// only once they post it (ReleaseAnswer). It is no request of a person:
// the assistant module's api calls it before it gives the run that data,
// and the hold stays. ErrAnswerClosed for an answer that is no longer
// open or is for someone else.
func (s *Service) HoldAnswer(ctx context.Context, replyID, forID uuid.UUID) error {
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, _ *chat.Events) error {
		reply, err := tx.MessageForUpdate(ctx, replyID)
		if err != nil {
			return err
		}
		switch {
		case reply.Answer.HeldFor == forID:
			return nil
		case !reply.Answer.Open() || reply.Deleted() || reply.Answer.For != forID:
			return chat.ErrAnswerClosed
		}
		return tx.HoldAnswer(ctx, reply.ID, forID)
	})
}

// ReleaseAnswer posts text as the held answer's, closed done, for forID,
// the person it is held for, once they reviewed it: as its assistant
// would have written it, with its mentions and notifications. The
// assistant module's api calls it with the text the person saw.
// ErrAnswerClosed for an answer not held for forID or not waiting for
// their review.
func (s *Service) ReleaseAnswer(ctx context.Context, replyID, forID uuid.UUID, text string) error {
	text = chat.AnswerText(text)
	done := chat.Answer{State: chat.AnswerDone}
	set, err := s.mentioned(ctx, replyID, text, done)
	if err != nil {
		return err
	}
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		reply, err := s.reviewed(ctx, tx, replyID, forID)
		if err != nil {
			return err
		}
		return s.write(ctx, tx, events, reply, text, done, set)
	})
}

// KeepAnswerPrivate closes the held answer done for forID without its
// text (chat.ProblemKeptPrivate): the person kept it to themself. Only
// the waiting notification ends; nobody else hears of it.
func (s *Service) KeepAnswerPrivate(ctx context.Context, replyID, forID uuid.UUID) error {
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		reply, err := s.reviewed(ctx, tx, replyID, forID)
		if err != nil {
			return err
		}
		if err := tx.Notify(ctx, notify.Gone{MessageID: reply.ID, ChannelID: reply.ChannelID}); err != nil {
			return err
		}
		reply.Answer = chat.Answer{State: chat.AnswerDone, Problem: chat.ProblemKeptPrivate, ClosedAt: s.k.Now()}
		events.Add(chat.AnswerClosedEvent(reply))
		if err := tx.SetAnswer(ctx, reply.ID, reply.Answer); err != nil {
			return err
		}
		return s.k.AnswerClosed(ctx, reply.ID, reply.Answer)
	})
}

// reviewed is the locked answer held for forID that waits for their
// review.
func (s *Service) reviewed(ctx context.Context, tx Store, replyID, forID uuid.UUID) (chat.Message, error) {
	reply, err := tx.MessageForUpdate(ctx, replyID)
	if err != nil {
		return chat.Message{}, err
	}
	a := reply.Answer
	if reply.Deleted() || a.HeldFor != forID || forID == (uuid.UUID{}) || a.State != chat.AnswerWaiting || a.WaitingFor != chat.WaitingReview {
		return chat.Message{}, chat.ErrAnswerClosed
	}
	return reply, nil
}
