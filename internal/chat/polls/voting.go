// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package polls

import (
	"context"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Voter refuses a vote on a poll from an account that is no person (an
// assistant, an integration's or a workflow's account, a service
// account): a poll counts people's votes, and its decision acts in the
// channel as theirs (docs/explanation/documents-and-polls.md, "Outcome"). It is checked as the vote
// comes in, so the counts hold only people's votes whatever the ballot
// keeps of who voted.
func Voter(ctx context.Context, k chat.Kernel, userID uuid.UUID) error {
	kinds, err := k.Accounts().Kinds(ctx, []uuid.UUID{userID})
	if err != nil {
		return err
	}
	if kinds[userID] != identity.KindPerson {
		return fmt.Errorf("%w: only people vote on a poll", chat.ErrForbidden)
	}
	return nil
}

// hasVotes reports whether someone voted on the poll p: an answer, or on
// an anonymous poll, which keeps none, a voter.
func hasVotes(ctx context.Context, tx chat.Store, p chat.Poll) (bool, error) {
	if p.Anonymous() {
		return tx.AnonymousPollHasVotes(ctx, p.MessageID)
	}
	ids := []uuid.UUID{p.MessageID}
	sums, err := tx.AnswerSummaries(ctx, ids, uuid.UUID{})
	return sums[p.MessageID].Count > 0, err
}

// Unvoted refuses a new question for the message m locked in tx when it
// is a poll someone voted on: the votes, and the decision recorded from
// them, answer the question as it was asked. A message that is no poll
// passes.
func Unvoted(ctx context.Context, tx chat.Store, messageID uuid.UUID) error {
	ids := []uuid.UUID{messageID}
	polls, err := tx.PollsOf(ctx, ids)
	if err != nil {
		return err
	}
	p, ok := polls[messageID]
	if !ok {
		return nil
	}
	voted, err := hasVotes(ctx, tx, p)
	if err != nil {
		return err
	}
	if voted {
		return fmt.Errorf("%w: the poll has votes; its question stays as they answered it", chat.ErrConflict)
	}
	return nil
}
