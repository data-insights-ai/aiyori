// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package forms

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
)

// Posted is the view of the interaction a message was just
// posted with: no answers yet.
func Posted(m chat.Message, n *chat.NewInteraction) *chat.InteractionView {
	if n == nil {
		return nil
	}
	return &chat.InteractionView{MessageID: m.ID, UI: n.UI, People: n.People, PerPerson: n.PerPerson, UpdatedAt: m.CreatedAt}
}

// DeleteParts deletes what a deleted message carried besides its files:
// its reactions and acknowledgements, its buttons and form with their
// answers, and a sealed poll with its ballots, which are personal data.
func DeleteParts(ctx context.Context, tx chat.Store, messageID uuid.UUID) error {
	for _, del := range []func(context.Context, uuid.UUID) error{
		tx.DeleteReactionsOfMessage, tx.DeleteAcknowledgementsOfMessage, tx.DeleteInteraction, tx.DeleteSealedPoll,
	} {
		if err := del(ctx, messageID); err != nil {
			return err
		}
	}
	return nil
}

// AttachParts stores what a new message is posted with besides its text:
// its files, its buttons and form, held to their rules (the post's
// response shows the form as stored, so in.Interaction takes the result),
// and the poll that form is derived from (polls.Prepare).
func AttachParts(ctx context.Context, tx chat.Store, a chat.Access, m chat.Message, in chat.NewMessage) ([]chat.Attachment, error) {
	files, err := files.Attach(ctx, tx, a, m.ID, in.AttachmentIDs)
	if err != nil || in.Interaction == nil {
		return files, err
	}
	n, err := in.Interaction.Checked()
	if err != nil {
		return nil, err
	}
	*in.Interaction = n
	err = tx.InsertInteraction(ctx, chat.Interaction{
		MessageID: m.ID, UI: n.UI, People: n.People, PerPerson: n.PerPerson, UpdatedAt: m.CreatedAt,
	})
	if err != nil {
		return nil, err
	}
	return files, polls.Attach(ctx, tx, m, in)
}
