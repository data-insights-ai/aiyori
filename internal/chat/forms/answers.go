// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package forms

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// Who reads the answers to a form: its sender, every reader of a poll
// with open ballots, and nobody those of an anonymous poll.

// InteractionAnswers lists the answers to the caller's own message with
// their values, by account, after the cursor account id. Only its sender
// reads them: values are personal data.
func (s *Service) InteractionAnswers(ctx context.Context, messageID, after uuid.UUID, limit int) (chat.Page[chat.InteractionAnswer], error) {
	_, _, err := s.sent(ctx, messageID)
	if errors.Is(err, chat.ErrForbidden) {
		err = s.openBallots(ctx, messageID)
	}
	if err == nil {
		err = s.notAnonymous(ctx, messageID)
	}
	if err != nil {
		return chat.Page[chat.InteractionAnswer]{}, err
	}
	limit = paging.Limit(limit)
	answers, err := s.store.InteractionAnswers(ctx, messageID, after, limit+1)
	if err != nil {
		return chat.Page[chat.InteractionAnswer]{}, err
	}
	return chat.PageOf(answers, limit, func(a chat.InteractionAnswer) uuid.UUID { return a.UserID }), nil
}

// InteractionAnswerOf is one person's answer to the caller's own message:
// what an assistant woken by it, or an integration sending it, reads.
func (s *Service) InteractionAnswerOf(ctx context.Context, messageID, userID uuid.UUID) (chat.InteractionAnswer, error) {
	if _, _, err := s.sent(ctx, messageID); err != nil {
		return chat.InteractionAnswer{}, err
	}
	if err := s.notAnonymous(ctx, messageID); err != nil {
		return chat.InteractionAnswer{}, err
	}
	return s.store.InteractionAnswerOf(ctx, messageID, userID)
}

// openBallots lets every reader of a poll with open ballots list its
// votes: who chose what is what the poll shows them (docs/explanation/documents-and-polls.md). Anything
// else is ErrForbidden, as the values are the sender's to read.
func (s *Service) openBallots(ctx context.Context, messageID uuid.UUID) error {
	m, _, err := s.k.Message(ctx, messageID)
	if err != nil {
		return err
	}
	found, err := s.store.PollsOf(ctx, []uuid.UUID{messageID})
	switch {
	case err != nil:
		return err
	case m.Deleted():
		return chat.ErrNotFound
	case found[messageID].Ballot != chat.BallotOpen:
		return chat.ErrForbidden
	}
	return nil
}

// notAnonymous refuses the answers of an anonymous poll to everyone, its
// sender too: it keeps none, and one a release before polls stored after
// a rollback names its voter (docs/explanation/documents-and-polls.md).
func (s *Service) notAnonymous(ctx context.Context, messageID uuid.UUID) error {
	found, err := s.store.PollsOf(ctx, []uuid.UUID{messageID})
	if err != nil {
		return err
	}
	if found[messageID].Anonymous() {
		return fmt.Errorf("%w: nobody reads who chose what on an anonymous poll", chat.ErrForbidden)
	}
	return nil
}
