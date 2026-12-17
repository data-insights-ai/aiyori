// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package forms

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// Messages with buttons and forms: the sender posts a UI (Post with
// NewMessage.Interaction, or ShowInteraction on an assistant's answer),
// those it names answer (AnswerInteraction), the sender reads the answers
// and changes or closes it (InteractionAnswers, UpdateInteraction).

// AnswerInteraction answers a message's buttons or form as the caller:
// one of its Buttons' actions with the values of its fields. The caller
// must be a member who may post in the channel and one of the people it
// names; each answers once, and without PerPerson the first answer closes
// it (ErrConflict for a closed one or a second answer). An answer to an
// assistant's answer opens a new answer of the assistant in its thread,
// which reads it (InteractionAnswerOf). Integrations hear of it through
// interaction.answered.
func (s *Service) AnswerInteraction(ctx context.Context, messageID uuid.UUID, action string, values map[string]rich.FieldValue) (chat.MessageView, error) {
	m, a, err := s.k.Message(ctx, messageID)
	if err != nil {
		return chat.MessageView{}, err
	}
	if !a.Joined() {
		return chat.MessageView{}, chat.ErrForbidden
	}
	if err := s.k.Postable(ctx, a, chat.ActAnswer); err != nil {
		return chat.MessageView{}, err
	}
	err = chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		locked, err := tx.MessageForUpdate(ctx, messageID)
		if err != nil {
			return err
		}
		i, err := tx.InteractionForUpdate(ctx, messageID)
		if err != nil {
			return err
		}
		if err := answerable(locked, i, a.Caller.UserID); err != nil {
			return err
		}
		if err := i.UI.CheckAnswer(action, values); err != nil {
			return err
		}
		return s.storeAnswer(ctx, tx, events, locked, i, chat.InteractionAnswer{
			MessageID: messageID, UserID: a.Caller.UserID, Action: action, Values: values, AnsweredAt: s.k.Now(),
		})
	})
	if err != nil {
		return chat.MessageView{}, err
	}
	s.k.Record(ctx, a.Caller, audit.InteractionAnswered, "messages/"+messageID.String(), map[string]string{"channelId": m.ChannelID.String()})
	return s.k.View(ctx, messageID)
}

// answerable refuses an answer to a deleted or closed message and from
// someone it does not name.
func answerable(m chat.Message, i chat.Interaction, userID uuid.UUID) error {
	switch {
	case m.Deleted():
		return chat.ErrNotFound
	case i.Closed():
		return fmt.Errorf("%w: the message takes no more answers", chat.ErrConflict)
	case !i.May(userID):
		return chat.ErrForbidden
	}
	return nil
}

// storeAnswer stores ans, closes i when it takes one answer only, and
// wakes the assistant whose answer i is.
func (s *Service) storeAnswer(ctx context.Context, tx Store, events *chat.Events, m chat.Message, i chat.Interaction, ans chat.InteractionAnswer) error {
	added, err := tx.InsertInteractionAnswer(ctx, ans)
	if err != nil {
		return err
	}
	if !added {
		return fmt.Errorf("%w: answered already", chat.ErrConflict)
	}
	if !i.PerPerson {
		i.ClosedAt, i.UpdatedAt = &ans.AnsweredAt, ans.AnsweredAt
		if err := tx.UpdateInteraction(ctx, i); err != nil {
			return err
		}
	}
	events.Add(chat.InteractionEvent(chat.InteractionAnswered, m, ans.UserID))
	if i.Wake == nil {
		return nil
	}
	c, err := tx.ChannelByID(ctx, m.ChannelID)
	if err != nil {
		return err
	}
	return wake.Open(ctx, s.k, tx, events, c, wake.Request{
		ReplyID: uuid.NewV7(), AssistantID: m.AuthorID, For: i.Wake.For, KeyID: i.Wake.KeyID, ChannelID: m.ChannelID,
		ThreadRootID: m.ThreadRootID, Asked: i.Wake.Asked,
		Wake: chat.Wake{Kind: chat.WakeAnswer, ItemID: m.ID, AnsweredBy: ans.UserID},
	}, s.k.Now())
}

// UpdateInteraction changes the UI of the caller's own message, or
// closes it; only its sender may, while a member; a new UI only while it
// may post there (an announcement channel's poster). A closed one
// stays closed. A person replaces the UI only within the
// workspace's edit window, as they edit text, so what others answered is
// not reworded later; integrations and assistants replace it whenever,
// since they answer an answer by showing its outcome. Closing is always
// allowed. Earlier UIs are not kept as versions: the answers keep their
// action and values, and every change is audited.
func (s *Service) UpdateInteraction(ctx context.Context, messageID uuid.UUID, change chat.InteractionChange) (chat.MessageView, error) {
	if change.UI != nil {
		if err := change.UI.Check(); err != nil {
			return chat.MessageView{}, err
		}
	} else if !change.Close {
		return chat.MessageView{}, fmt.Errorf("%w: ui or closed: a change changes at least one", chat.ErrInvalidInput)
	}
	m, a, err := s.sent(ctx, messageID)
	if err != nil {
		return chat.MessageView{}, err
	}
	if err := chat.Writable(a.Channel); err != nil {
		return chat.MessageView{}, err
	}
	if change.UI != nil {
		// A new UI says something anew: only who may post there now. Closing
		// stays open, as deleting does.
		if err := s.k.MayAct(ctx, a, chat.ActOf(m.ThreadRootID, m.AlsoInChannel)); err != nil {
			return chat.MessageView{}, err
		}
		if err := s.mayReplaceUI(ctx, m); err != nil {
			return chat.MessageView{}, err
		}
	}
	err = chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		i, err := tx.InteractionForUpdate(ctx, messageID)
		if err != nil {
			return err
		}
		now := s.k.Now()
		if change.UI != nil {
			i.UI = *change.UI
		}
		if change.Close && !i.Closed() {
			i.ClosedAt = &now
		}
		i.UpdatedAt = now
		events.Add(chat.InteractionEvent(chat.InteractionUpdated, m, a.Caller.UserID))
		return tx.UpdateInteraction(ctx, i)
	})
	if err != nil {
		return chat.MessageView{}, err
	}
	s.k.Record(ctx, a.Caller, audit.InteractionUpdated, "messages/"+messageID.String(), map[string]string{"channelId": m.ChannelID.String()})
	return s.k.View(ctx, messageID)
}

// mayReplaceUI holds a person's change of their message's UI to the
// workspace's edit window (UpdateInteraction).
func (s *Service) mayReplaceUI(ctx context.Context, m chat.Message) error {
	kind, err := s.k.AuthorKind(ctx, m.AuthorID)
	if err != nil || kind != identity.KindPerson {
		return err
	}
	rules, err := s.k.Rules(ctx)
	if err != nil {
		return err
	}
	return s.k.InWindow("changed", rules.EditWindowMinutes, m)
}

// InteractionAnswers lists the answers to the caller's own message with
// their values, by account, after the cursor account id. Only its sender
// reads them: values are personal data.
func (s *Service) InteractionAnswers(ctx context.Context, messageID, after uuid.UUID, limit int) (chat.Page[chat.InteractionAnswer], error) {
	if _, _, err := s.sent(ctx, messageID); err != nil {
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
	return s.store.InteractionAnswerOf(ctx, messageID, userID)
}

// sent loads the caller's own message that is not deleted while they
// are a member of its channel, as editing does; ErrForbidden for
// another's, which they read, and after they left.
func (s *Service) sent(ctx context.Context, messageID uuid.UUID) (chat.Message, chat.Access, error) {
	m, a, err := s.k.Message(ctx, messageID)
	switch {
	case err != nil:
		return chat.Message{}, chat.Access{}, err
	case m.Deleted():
		return chat.Message{}, chat.Access{}, chat.ErrNotFound
	case m.AuthorID != a.Caller.UserID || !a.Joined():
		return chat.Message{}, chat.Access{}, chat.ErrForbidden
	}
	return m, a, nil
}

// ShowInteraction gives the caller's open answer buttons and a form, in
// place of any it showed: what an assistant's tool and a connector's
// A2UI result do. Only wake.For, who asked, answers it: the first answer
// closes it and opens a new answer of the assistant in the thread, asked
// as wake says and with that person's scopes.
func (s *Service) ShowInteraction(ctx context.Context, replyID uuid.UUID, n chat.NewInteraction, wake chat.InteractionWake) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	if wake.Asked != chat.AskedByMention && wake.Asked != chat.AskedByDirect || wake.For == (uuid.UUID{}) {
		return fmt.Errorf("%w: an interaction wakes an answer asked by someone, by a mention or in a direct conversation", chat.ErrInvalidInput)
	}
	if len(n.People) > 0 && !slices.Equal(n.People, []uuid.UUID{wake.For}) {
		return fmt.Errorf("%w: people: only the person who asked answers an assistant's form", chat.ErrInvalidInput)
	}
	n.People = []uuid.UUID{wake.For}
	if n, err = n.Checked(); err != nil {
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
		i := chat.Interaction{MessageID: replyID, UI: n.UI, People: n.People, UpdatedAt: s.k.Now(), Wake: &wake}
		events.Add(chat.MessageEvent(chat.AnswerUpdated, reply))
		switch _, err := tx.InteractionForUpdate(ctx, replyID); {
		case errors.Is(err, chat.ErrNotFound):
			return tx.InsertInteraction(ctx, i)
		case err != nil:
			return err
		}
		return tx.UpdateInteraction(ctx, i)
	})
}
