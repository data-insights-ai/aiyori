// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package polls

import (
	"context"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// An anonymous poll (ADR 0038) keeps no answer: it stores that a person
// voted, without a time, and the choice apart from it. A final choice is
// only an increment of a per-option counter; a changeable one is filed
// under a key derived from the person and a secret of the poll until
// closing (Seal) adds it to the counters and deletes it, its key and the
// secret. Its vote goes to no sender, assistant or webhook, emits no
// event and is not audited until closing (Audit). Readers see no count
// before closing, which shows how many voted and, from chat.CountsFrom
// voters on, the votes of each option: any count shown earlier would
// tell, by its change, how the latest voters chose.

// Ballots is what an anonymous poll keeps of its votes; chat's postgres
// store implements it.
type Ballots interface {
	// AddVoter notes that userID voted on the poll; false when they had.
	AddVoter(ctx context.Context, messageID, userID uuid.UUID) (bool, error)
	// CountChoice adds a final choice to the poll's counters.
	CountChoice(ctx context.Context, messageID uuid.UUID, selected []string) error
	// FileChoice files userID's changeable choice under their key, in
	// place of an earlier one; ErrConflict once the poll was sealed.
	FileChoice(ctx context.Context, messageID, userID uuid.UUID, selected []string) error
	// SealPoll adds the filed choices to the counters, deletes them and
	// the secret, writes the counters and voters anew, so no row and no
	// row's last writer links a voter to a choice, and keeps how many
	// voted, which readers see from now; it returns the voters, by
	// account. Keeping a deleted poll for a legal hold seals it too
	// (chat.HoldStore.KeepDeleted).
	SealPoll(ctx context.Context, messageID uuid.UUID) ([]uuid.UUID, error)
}

// Vote stores the vote of userID, an account of kind, for the values
// selected on the anonymous poll p of m, in the transaction that locked
// m, its form and p. Only a person votes: every count is people's, and
// a count kept apart for other accounts would show the choice of the
// few that voted. Without replace a second vote is ErrConflict; with it,
// on a changeable poll, it takes the place of the earlier one.
func Vote(ctx context.Context, tx Ballots, m chat.Message, p chat.Poll, userID uuid.UUID, kind identity.Kind, selected []string, replace bool) error {
	if kind != identity.KindPerson {
		return fmt.Errorf("%w: only people vote on an anonymous poll, not a %s account", chat.ErrForbidden, kind)
	}
	added, err := tx.AddVoter(ctx, m.ID, userID)
	if err != nil {
		return err
	}
	if !added && !replace {
		return fmt.Errorf("%w: answered already", chat.ErrConflict)
	}
	if p.Changeable() {
		return tx.FileChoice(ctx, m.ID, userID, selected)
	}
	return tx.CountChoice(ctx, m.ID, selected)
}

// Seal ends what could link the anonymous poll p's voters to their
// choices and returns its voters, for Audit; nothing for an open poll. It
// deletes regardless of a legal hold, which keeps no anonymous choice
// (ADR 0038), under the holds' lock as every removal (chat.HoldsLock).
func Seal(ctx context.Context, tx interface {
	Ballots
	chat.HoldStore
}, p chat.Poll,
) ([]uuid.UUID, error) {
	if !p.Anonymous() {
		return nil, nil
	}
	if err := tx.LockHolds(ctx); err != nil {
		return nil, err
	}
	return tx.SealPoll(ctx, p.MessageID)
}

// Audit writes, after the transaction that sealed the anonymous poll of
// m, one entry per voter that they voted: never what, and at closing,
// never when.
func Audit(ctx context.Context, k chat.Kernel, m chat.Message, voters []uuid.UUID) {
	for _, id := range voters {
		k.Record(ctx, identity.Principal{UserID: id}, audit.PollVoted, "messages/"+m.ID.String(), map[string]string{"channelId": m.ChannelID.String()})
	}
}
