// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package rules

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
	"github.com/data-insights-ai/aiyori/internal/chat/wakes"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// MessagePosted fires the channel's message and file rules on a new
// message. It is no request of a person: the api's relay calls it for
// chat's message.posted, again when it fails, so firing is idempotent: a
// message asks each assistant once (chat.WakeAssistant). Each rule reads
// the message as its assistant, which must be enabled and a member of a
// channel whose assistant mode is not off. A message of an assistant
// (every answer, the rule's own too) fires nothing, nor does one that
// mentions the rule's assistant, which its mention answers: no rule
// chains into another or into itself. A channel past its runs of the
// hour fires no more until one ages out.
func (s *Service) MessagePosted(ctx context.Context, channelID, messageID uuid.UUID) error {
	rules, err := s.active(ctx, channelID, KindMessage, KindFile)
	if err != nil || len(rules) == 0 {
		return err
	}
	for _, r := range rules {
		m, text, ok, err := s.readMessage(ctx, r, messageID)
		if err != nil {
			return err
		}
		if !ok || !r.matches(text, m.AuthorID, len(m.Attachments)) {
			continue
		}
		if err := s.fire(ctx, r, m.Message); err != nil {
			return err
		}
	}
	return nil
}

// MemberAdded fires the channel's member rules for a person who joined,
// once per rule and person. Like MessagePosted it is the relay's, on
// chat's member.added, and may run again.
func (s *Service) MemberAdded(ctx context.Context, channelID, userID uuid.UUID) error {
	rules, err := s.active(ctx, channelID, KindMember)
	if err != nil || len(rules) == 0 {
		return err
	}
	kinds, err := s.accounts.Kinds(ctx, []uuid.UUID{userID})
	if err != nil || kinds[userID] != identity.KindPerson {
		return err
	}
	for _, r := range rules {
		if _, ok := s.place(ctx, r); !ok {
			continue
		}
		if err := s.fireOnce(ctx, r, userID); err != nil {
			return err
		}
	}
	return nil
}

// active returns the channel's rules of kinds whose assistants are
// enabled.
func (s *Service) active(ctx context.Context, channelID uuid.UUID, kinds ...Kind) ([]Rule, error) {
	rules, err := s.store.ActiveRules(ctx, channelID, kinds)
	if err != nil || len(rules) == 0 {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(rules))
	for _, r := range rules {
		ids = append(ids, r.AssistantID)
	}
	enabled, err := s.accounts.ActiveOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(rules, func(r Rule) bool { return !slices.Contains(enabled, r.AssistantID) }), nil
}

// place reads the rule's channel as its assistant: it must be a member,
// and the channel one a run may answer in (not direct, encrypted,
// archived or with assistants off).
func (s *Service) place(ctx context.Context, r Rule) (chat.ChannelView, bool) {
	c, err := s.chat.Channel(actingAs(ctx, r.AssistantID), r.ChannelID)
	if err != nil || c.Role == "" || c.Kind == chat.KindDirect || c.Encrypted || c.Archived() || c.AssistantMode == chat.AssistantOff {
		return chat.ChannelView{}, false
	}
	return c, true
}

// readMessage reads the message as the rule's assistant, with its text;
// ok is false when the rule may not fire on it.
func (s *Service) readMessage(ctx context.Context, r Rule, messageID uuid.UUID) (chat.MessageView, string, bool, error) {
	if _, ok := s.place(ctx, r); !ok {
		return chat.MessageView{}, "", false, nil
	}
	as := actingAs(ctx, r.AssistantID)
	m, err := s.chat.Message(as, messageID)
	if errors.Is(err, chat.ErrNotFound) || errors.Is(err, chat.ErrForbidden) {
		return chat.MessageView{}, "", false, nil
	}
	if err != nil {
		return chat.MessageView{}, "", false, err
	}
	if m.ChannelID != r.ChannelID || m.Deleted() || m.AuthorKind == identity.KindAssistant || m.Answer.State != "" {
		return chat.MessageView{}, "", false, nil
	}
	bodies, err := s.chat.Bodies(as, r.ChannelID, []uuid.UUID{messageID})
	if errors.Is(err, chat.ErrEncrypted) || errors.Is(err, chat.ErrNotFound) {
		return chat.MessageView{}, "", false, nil
	}
	if err != nil {
		return chat.MessageView{}, "", false, err
	}
	text := bodies[messageID]
	// A mention of the assistant is answered as one (chat's answers).
	if people, _ := mentions.IDs(text); slices.Contains(people, r.AssistantID) {
		return chat.MessageView{}, "", false, nil
	}
	return m, text, true, nil
}

// fire opens the rule's answer to m in m's thread.
func (s *Service) fire(ctx context.Context, r Rule, m chat.Message) error {
	if taken, err := s.take(ctx, r.ChannelID); err != nil || !taken {
		return err
	}
	return s.wake(ctx, wake.Request{
		ReplyID: uuid.NewV7(), AssistantID: r.AssistantID, ChannelID: r.ChannelID, ThreadRootID: cmp.Or(m.ThreadRootID, m.ID),
		MessageID: m.ID, Asked: chat.AskedByEventRule, Wake: wakes.Wake{Kind: wakes.WakeEventRule, ItemID: r.ID, Instruction: r.Instruction},
	})
}

// fireOnce opens the rule's answer in the channel for a person who
// joined, unless it did for them before.
func (s *Service) fireOnce(ctx context.Context, r Rule, person uuid.UUID) error {
	first, err := s.store.Fire(ctx, r.ID, person, s.now())
	if err != nil || !first {
		return err
	}
	taken, err := s.take(ctx, r.ChannelID)
	if err != nil || !taken {
		return errors.Join(err, s.store.Unfire(ctx, r.ID, person))
	}
	err = s.wake(ctx, wake.Request{
		ReplyID: uuid.NewV7(), AssistantID: r.AssistantID, ChannelID: r.ChannelID, Asked: chat.AskedByEventRule,
		Wake: wakes.Wake{Kind: wakes.WakeEventRule, ItemID: r.ID, Instruction: r.Instruction, Subject: person},
	})
	if err != nil {
		return errors.Join(err, s.store.Unfire(ctx, r.ID, person))
	}
	return nil
}

// wake opens the answer; a channel archived or gone meanwhile opens none,
// nor an announcement channel whose posters do not name the assistant.
func (s *Service) wake(ctx context.Context, req wake.Request) error {
	err := s.chat.WakeAssistant(ctx, req)
	if errors.Is(err, chat.ErrNotFound) || errors.Is(err, chat.ErrArchived) || errors.Is(err, chat.ErrNotPoster) {
		return nil
	}
	return err
}

// take records an answer a rule of the channel is about to open, unless
// the rules opened their answers of the hour: past that a rule fires
// nothing. The work role holds the same bound when a run starts.
func (s *Service) take(ctx context.Context, channelID uuid.UUID) (bool, error) {
	now := s.now()
	taken, err := s.store.TakeRun(ctx, channelID, now, now.Add(-time.Hour), s.perHour)
	if err == nil && !taken {
		s.logger.LogAttrs(ctx, slog.LevelInfo, "event rules: the channel's answers of the hour are used up", slog.String("channel", channelID.String()))
	}
	return taken, err
}
