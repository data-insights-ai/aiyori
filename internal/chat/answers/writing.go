// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answers

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
	"github.com/data-insights-ai/aiyori/internal/chat/notices"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// maxStale is how many open answers StaleAnswers returns at once.
const maxStale = 100

// StaleAnswers returns up to a hundred answers, oldest first, still
// queued or writing that were opened before t. It is no request of a
// person: the assistant module's sweep (internal/app) closes those of
// them no job works on any more.
func (s *Service) StaleAnswers(ctx context.Context, t time.Time) ([]OpenAnswer, error) {
	return s.store.OpenAnswersBefore(ctx, t, maxStale)
}

// WriteAnswer stores an assistant's answer as it is so far, or closed:
// its text (empty keeps the current one) and state. Only the assistant
// it belongs to writes it, and only while it is open (ErrAnswerClosed
// after). Text, and the state writing, need the assistant to be enabled
// and a member of a writable channel, so a removed or disabled assistant
// stops at its next write; closing without text does not, so its answer
// still shows why it ended. Closing it, and waiting for the person to
// confirm, tell people in the same transaction (notices.AnswerChanged).
// A done answer mentions the people it names as a person's message does
// (mentions.RecordAnswer, notices.Mentioned), but no group and not the channel
// (mentions.OfAnswer).
// An answer held for its person (HoldAnswer) takes no text from its
// assistant: chat.ErrAnswerHeld.
func (s *Service) WriteAnswer(ctx context.Context, replyID uuid.UUID, text string, answer chat.Answer) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	text = chat.AnswerText(text)
	if text != "" || answer.Open() {
		if err := s.k.MayWrite(ctx, replyID); err != nil {
			return err
		}
	}
	set, err := s.mentioned(ctx, replyID, text, answer)
	if err != nil {
		return err
	}
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		reply, err := tx.MessageForUpdate(ctx, replyID)
		if err != nil {
			return err
		}
		if reply.AuthorID != p.UserID || !reply.Answer.Open() || reply.Deleted() {
			return chat.ErrAnswerClosed
		}
		if text != "" && reply.Answer.HeldFor != (uuid.UUID{}) {
			return chat.ErrAnswerHeld
		}
		return s.write(ctx, tx, events, reply, text, answer, set)
	})
}

// write stores the locked reply's text, state and mentions, and tells
// people of them.
func (s *Service) write(ctx context.Context, tx Store, events *chat.Events, reply chat.Message, text string, answer chat.Answer, set mentions.Set) error {
	if text != "" {
		if err := tx.PutFirstVersion(ctx, chat.Version{MessageID: reply.ID, Number: 1, Markdown: text, CreatedAt: s.k.Now()}); err != nil {
			return err
		}
	}
	updated := chat.MessageEvent(chat.AnswerUpdated, reply)
	if !answer.Open() {
		// The notices date the answer's news from its close; its state
		// stays the old one, which AnswerChanged compares with.
		answer.ClosedAt = s.k.Now()
		reply.Answer.ClosedAt = answer.ClosedAt
		updated = chat.AnswerClosedEvent(reply)
	}
	events.Add(updated)
	if err := tx.SetAnswer(ctx, reply.ID, answer); err != nil {
		return err
	}
	if !answer.Open() {
		// Its invocation closes with it (ADR 0040).
		if err := s.k.AnswerClosed(ctx, reply.ID, answer); err != nil {
			return err
		}
	}
	told, err := mention(ctx, tx, events, reply, answer, set)
	if err != nil {
		return err
	}
	return notices.AnswerChanged(ctx, tx, reply, answer.State, told)
}

// mention records a done answer's mentions and tells those it names;
// told are they.
func mention(ctx context.Context, tx Store, events *chat.Events, reply chat.Message, answer chat.Answer, set mentions.Set) (told []uuid.UUID, err error) {
	if answer.State != chat.AnswerDone {
		return nil, nil
	}
	if told, err = mentions.RecordAnswer(ctx, tx, events, reply, set); err != nil {
		return nil, err
	}
	return told, notices.Mentioned(ctx, tx, reply, told)
}

// mentioned is who the answer mentions once it closes done with text, or
// with the text it has (text empty); nobody before, and nobody when its
// assistant no longer reads the channel.
func (s *Service) mentioned(ctx context.Context, replyID uuid.UUID, text string, answer chat.Answer) (mentions.Set, error) {
	if answer.State != chat.AnswerDone {
		return mentions.Set{}, nil
	}
	_, a, err := s.k.ReadMessage(ctx, replyID)
	if errors.Is(err, chat.ErrNotFound) || errors.Is(err, chat.ErrForbidden) {
		return mentions.Set{}, nil
	} else if err != nil {
		return mentions.Set{}, err
	}
	if text == "" {
		versions, err := s.store.VersionsOfMessage(ctx, replyID)
		if err != nil || len(versions) == 0 {
			return mentions.Set{}, err
		}
		text = versions[len(versions)-1].Markdown
	}
	return s.mentions.OfAnswer(ctx, a, text)
}

// PlaceAnswer shows on the caller's answer that waits for a sandbox the
// place of its run in the queue, zero once it runs, and tells readers
// (answer.updated). An answer that no longer waits for its sandbox is
// left alone: the place came late.
func (s *Service) PlaceAnswer(ctx context.Context, replyID uuid.UUID, place int) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		reply, err := tx.MessageForUpdate(ctx, replyID)
		if err != nil {
			return err
		}
		if reply.AuthorID != p.UserID {
			return chat.ErrAnswerClosed
		}
		placed, err := tx.PlaceAnswer(ctx, replyID, place)
		if placed {
			events.Add(chat.MessageEvent(chat.AnswerUpdated, reply))
		}
		return err
	})
}
