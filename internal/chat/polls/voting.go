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
// channel as theirs (ADR 0038, "Outcome"). It is checked as the vote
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
	if _, ok := polls[messageID]; !ok {
		return nil
	}
	sums, err := tx.AnswerSummaries(ctx, ids, uuid.UUID{})
	if err != nil {
		return err
	}
	if sums[messageID].Count > 0 {
		return fmt.Errorf("%w: the poll has votes; its question stays as they answered it", chat.ErrConflict)
	}
	return nil
}
