// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package steps

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/imports"

	"github.com/data-insights-ai/aiyori/internal/chat/importing"
)

// givenAck is What of an acknowledgement; a reaction's is its emoji.
const givenAck = "ack"

// notGiven leaves in only the reactions and acknowledgements no earlier
// run gave its message, at one read, and returns the records to keep
// once it is imported.
func (w *worker) notGiven(ctx context.Context, in *importing.ImportedMessage) ([]imports.Given, error) {
	if len(in.Reactions) == 0 && len(in.Acknowledgements) == 0 {
		return nil, nil
	}
	had, err := w.s.p.Store.GivenTo(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	done := make(map[imports.Given]bool, len(had))
	for _, g := range had {
		g.RunID = uuid.UUID{}
		done[g] = true
	}
	var give []imports.Given
	keep := func(userID uuid.UUID, what string) bool {
		g := imports.Given{MessageID: in.ID, UserID: userID, What: what}
		if done[g] {
			return false
		}
		g.RunID = w.r.ID
		give = append(give, g)
		return true
	}
	reactions := in.Reactions[:0:0]
	for _, r := range in.Reactions {
		if keep(r.UserID, r.Emoji) {
			reactions = append(reactions, r)
		}
	}
	acks := in.Acknowledgements[:0:0]
	for _, a := range in.Acknowledgements {
		if keep(a.UserID, givenAck) {
			acks = append(acks, a)
		}
	}
	in.Reactions, in.Acknowledgements = reactions, acks
	return give, nil
}
