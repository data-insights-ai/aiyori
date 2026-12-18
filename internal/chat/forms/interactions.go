// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package forms

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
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
	return s.Answer(ctx, messageID, chat.Answering{Action: action, Values: values})
}

// Answer is AnswerInteraction with in.Replace, which replaces the
// caller's vote on a poll whose votes are changeable (ErrConflict on any
// other message). A poll takes no vote from its closesAt on. On a poll a
// legal hold covers, the replaced vote leaves the chat for the hold with
// the time it was replaced (ADR 0023), as a reaction taken back does.
func (s *Service) Answer(ctx context.Context, messageID uuid.UUID, in chat.Answering) (chat.MessageView, error) {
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
		return s.answerIn(ctx, tx, events, messageID, a.Caller.UserID, in)
	})
	if err != nil {
		return chat.MessageView{}, err
	}
	s.k.Record(ctx, a.Caller, audit.InteractionAnswered, "messages/"+messageID.String(), map[string]string{"channelId": m.ChannelID.String()})
	return s.k.View(ctx, messageID)
}

// answerIn stores userID's answer in tx, after locking the message, its
// form and its poll in that order (the poll round's too).
func (s *Service) answerIn(ctx context.Context, tx Store, events *chat.Events, messageID, userID uuid.UUID, in chat.Answering) error {
	locked, err := tx.MessageForUpdate(ctx, messageID)
	if err != nil {
		return err
	}
	i, err := tx.InteractionForUpdate(ctx, messageID)
	if err != nil {
		return err
	}
	if err := answerable(locked, i, userID); err != nil {
		return err
	}
	now := s.k.Now()
	poll, isPoll, err := pollOf(ctx, tx, messageID)
	if err != nil {
		return err
	}
	if isPoll {
		if err := s.votable(ctx, poll, userID, now); err != nil {
			return err
		}
	}
	if err := i.UI.CheckAnswer(in.Action, in.Values); err != nil {
		return err
	}
	ans := chat.InteractionAnswer{MessageID: messageID, UserID: userID, Action: in.Action, Values: in.Values, AnsweredAt: now}
	if in.Replace && (!isPoll || !poll.Changeable()) {
		return fmt.Errorf("%w: replace: only a vote on a poll whose votes are changeable", chat.ErrConflict)
	}
	if in.Replace {
		err = s.replaceVote(ctx, tx, events, locked, ans)
	} else {
		err = s.storeAnswer(ctx, tx, events, locked, i, ans)
	}
	if err != nil || !isPoll {
		return err
	}
	return polls.Voted(ctx, tx, locked, poll, userID)
}

// votable refuses a vote on a poll past its time, and one that is no
// person's (polls.Voter).
func (s *Service) votable(ctx context.Context, poll chat.Poll, userID uuid.UUID, now time.Time) error {
	if poll.Due(now) {
		return fmt.Errorf("%w: the poll closed", chat.ErrConflict)
	}
	return polls.Voter(ctx, s.k, userID)
}

// replaceVote stores ans in place of the person's vote; under a legal
// hold the replaced one leaves the chat for the hold.
func (s *Service) replaceVote(ctx context.Context, tx Store, events *chat.Events, m chat.Message, ans chat.InteractionAnswer) error {
	covered, err := s.k.CoveredNow(ctx, tx, m.ID)
	if err != nil {
		return err
	}
	if err := tx.ReplaceInteractionAnswer(ctx, ans, covered); err != nil {
		return err
	}
	events.Add(chat.InteractionEvent(chat.InteractionAnswered, m, ans.UserID))
	return nil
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
		Wake: wakes.Wake{Kind: wakes.WakeAnswer, ItemID: m.ID, AnsweredBy: ans.UserID},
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
	if errors.Is(err, chat.ErrForbidden) && change.UI == nil {
		m, a, err = s.ownersPoll(ctx, messageID)
	}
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
		return s.changeIn(ctx, tx, events, m, a.Caller.UserID, change)
	})
	if err != nil {
		return chat.MessageView{}, err
	}
	s.k.Record(ctx, a.Caller, audit.InteractionUpdated, "messages/"+messageID.String(), map[string]string{"channelId": m.ChannelID.String()})
	return s.k.View(ctx, messageID)
}

// changeIn applies change to the form of m in tx; closing a poll tells
// poll.closed once (polls.Closed). A poll's form is derived from the poll
// and keeps its UI.
func (s *Service) changeIn(ctx context.Context, tx Store, events *chat.Events, m chat.Message, by uuid.UUID, change chat.InteractionChange) error {
	i, err := tx.InteractionForUpdate(ctx, m.ID)
	if err != nil {
		return err
	}
	if _, isPoll, err := pollOf(ctx, tx, m.ID); err != nil || isPoll && change.UI != nil {
		return cmp.Or(err, fmt.Errorf("%w: ui: a poll's form is derived from the poll", chat.ErrInvalidInput))
	}
	now := s.k.Now()
	if change.UI != nil {
		i.UI = *change.UI
	}
	if change.Close && !i.Closed() {
		i.ClosedAt = &now
	}
	i.UpdatedAt = now
	events.Add(chat.InteractionEvent(chat.InteractionUpdated, m, by))
	if err := tx.UpdateInteraction(ctx, i); err != nil || !change.Close {
		return err
	}
	return polls.Closed(ctx, tx, events, m, i, now)
}

// ownersPoll loads a poll another member sent for the caller to close,
// while they own its channel (ADR 0038); ErrForbidden for any other.
func (s *Service) ownersPoll(ctx context.Context, messageID uuid.UUID) (chat.Message, chat.Access, error) {
	m, a, err := s.k.Message(ctx, messageID)
	if err != nil {
		return chat.Message{}, chat.Access{}, err
	}
	found, err := s.store.PollsOf(ctx, []uuid.UUID{messageID})
	switch {
	case err != nil:
		return chat.Message{}, chat.Access{}, err
	case m.Deleted():
		return chat.Message{}, chat.Access{}, chat.ErrNotFound
	case len(found) == 0 || !a.Owner():
		return chat.Message{}, chat.Access{}, chat.ErrForbidden
	}
	return m, a, nil
}

// openBallots lets every reader of a poll with open ballots list its
// votes: who chose what is what the poll shows them (ADR 0038). Anything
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

// pollOf reads and locks the poll of a message in tx; false for a message
// that is no poll.
func pollOf(ctx context.Context, tx Store, messageID uuid.UUID) (chat.Poll, bool, error) {
	p, err := tx.PollForUpdate(ctx, messageID)
	if errors.Is(err, chat.ErrNotFound) {
		return chat.Poll{}, false, nil
	}
	return p, err == nil, err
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
	_, _, err := s.sent(ctx, messageID)
	if errors.Is(err, chat.ErrForbidden) {
		err = s.openBallots(ctx, messageID)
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
