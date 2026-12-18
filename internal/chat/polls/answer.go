// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package polls

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// ShowPoll makes the caller's open answer replyID the poll in, as an
// assistant's form is shown on its answer (forms.ShowInteraction): the
// work role, where assistants answer, writes only its own answers, never
// a message of its own. The question in in.Markdown names the poll's
// choice; the answer's text is what the assistant writes. Prepare holds
// the poll to the same rules as a posted one. An answer that shows a
// form or a poll already is ErrConflict.
func (s *Service) ShowPoll(ctx context.Context, replyID uuid.UUID, in chat.NewMessage) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	if in.Poll == nil {
		return fmt.Errorf("%w: poll: required", chat.ErrInvalidInput)
	}
	if err := Prepare(ctx, s.k, &in); err != nil {
		return err
	}
	n, err := in.Interaction.Checked()
	if err != nil {
		return err
	}
	if err := s.k.MayWrite(ctx, replyID); err != nil {
		return err
	}
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		reply, err := tx.MessageForUpdate(ctx, replyID)
		if err != nil {
			return err
		}
		if err := reply.ShowsMore(p.UserID); err != nil {
			return err
		}
		switch _, err := tx.InteractionForUpdate(ctx, replyID); {
		case err == nil:
			return fmt.Errorf("%w: the answer shows a form or a poll already", chat.ErrConflict)
		case !errors.Is(err, chat.ErrNotFound):
			return err
		}
		i := chat.Interaction{MessageID: replyID, UI: n.UI, PerPerson: n.PerPerson, UpdatedAt: s.k.Now()}
		if err := tx.InsertInteraction(ctx, i); err != nil {
			return err
		}
		events.Add(chat.MessageEvent(chat.AnswerUpdated, reply))
		return Attach(ctx, tx, reply, in)
	})
}
