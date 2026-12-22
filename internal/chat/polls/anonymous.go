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

// An anonymous poll (docs/explanation/documents-and-polls.md) keeps no answer and, while it is open, no
// row that names a voter: a vote is kept under a key derived from the
// person and a secret of the poll, which only the api derives, with its
// choice when the votes are changeable, as a bare marker when they are
// final, whose choice is only an increment of per-option counters.
// Closing (Seal) derives who voted, writes them without a time, adds the
// choices to the counters and deletes the keys and the secret. Its vote
// goes to no sender, assistant or webhook, emits no event and is not
// audited until closing (Audit). Readers see no count before closing,
// which shows how many voted and, from chat.CountsFrom voters on, the
// votes of each option: any count shown earlier would tell, by its
// change, how the latest voters chose.

// BallotBox is what an anonymous poll keeps of its votes; chat's
// postgres store implements it.
type BallotBox interface {
	// FileVote keeps userID's vote under their key: selected on a
	// changeable poll, nil (a marker) on a final one. false when they had
	// voted; with replace their choice is then replaced. ErrConflict once
	// the poll was sealed.
	FileVote(ctx context.Context, messageID, userID uuid.UUID, selected []string, replace bool) (bool, error)
	// CountChoice adds a final choice to the poll's counters.
	CountChoice(ctx context.Context, messageID uuid.UUID, selected []string) error
	// SealPoll derives who voted, adds the filed choices to the counters,
	// deletes them, their keys and the secret, writes the counters anew
	// and the voters without a time, so no row and no row's last writer
	// links a voter to a choice, and keeps how many voted, which readers
	// see from now; it returns the voters, by account. Keeping a deleted
	// poll for a legal hold seals it too (chat.HoldStore.KeepDeleted).
	SealPoll(ctx context.Context, messageID uuid.UUID) ([]uuid.UUID, error)
}

// Vote stores the vote of userID, a person (Voter), for the values
// selected on the anonymous poll p of m, in the transaction that locked
// m, its form and p. Without replace a second vote is ErrConflict; with
// it, on a changeable poll, it takes the place of the earlier one.
func Vote(ctx context.Context, tx BallotBox, m chat.Message, p chat.Poll, userID uuid.UUID, selected []string, replace bool) error {
	filed := selected
	if !p.Changeable() {
		filed = nil // a marker: the choice is only in the counters
	}
	added, err := tx.FileVote(ctx, m.ID, userID, filed, replace && p.Changeable())
	switch {
	case err != nil:
		return err
	case !added && (!replace || !p.Changeable()):
		return fmt.Errorf("%w: answered already", chat.ErrConflict)
	case added && !p.Changeable():
		return tx.CountChoice(ctx, m.ID, selected)
	}
	return nil
}

// Seal ends what could link the anonymous poll p's voters to their
// choices and returns its voters, for Audit; nothing for an open poll. It
// deletes regardless of a legal hold, which keeps no anonymous choice
// (docs/explanation/documents-and-polls.md), under the holds' lock as every removal (chat.HoldsLock).
func Seal(ctx context.Context, tx interface {
	BallotBox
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
