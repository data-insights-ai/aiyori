// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package record

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// PollClosed records the decision of a poll that closed (chat.PollClosed)
// when it records one: the question, the option with the most votes and
// the counts, linked to the poll, by "poll". A tie, no vote, a deleted
// poll or an end-to-end encrypted channel adds nothing. It is in effect
// or a proposal as automation's entries are (settle). Its id is fixed by
// the poll, so the event heard twice records one decision.
func (s *Service) PollClosed(ctx context.Context, messageID uuid.UUID) error {
	o, err := s.Chat.Outcome(ctx, messageID)
	if errors.Is(err, chat.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	winner, ok := o.Winner()
	if !ok || !o.RecordsDecision || o.ClosedAt == nil || o.Encrypted || o.Message.Deleted() {
		return nil
	}
	bodies, err := s.Chat.Bodies(ctx, o.Message.ChannelID, []uuid.UUID{messageID})
	if err != nil {
		return err
	}
	text, err := entryText(pollText(bodies[messageID], winner, o.Options))
	if err != nil {
		return err
	}
	in, entries, err := s.pollDecision(ctx, o, text)
	if err != nil {
		return err
	}
	if err := s.settle(ctx, in, entries[0].By, o.Autonomy, entries); err != nil {
		return err
	}
	// A poll deleted since its outcome was read records nothing: its
	// deletion's message.deleted may have been heard already, and would
	// not take a decision stored after it. Read once more in the
	// transaction, which leaves only the instant up to its commit, far
	// shorter than the event's way through the outbox.
	_, err = s.insert(ctx, o.Message.AuthorID, in, entries, func(ctx context.Context) (bool, error) {
		again, err := s.Chat.Outcome(ctx, messageID)
		if errors.Is(err, chat.ErrNotFound) {
			return false, nil
		}
		return err == nil && !again.Message.Deleted(), err
	})
	return err
}

// ErrFull is a channel's record at one of its bounds (memory.MaxProposed,
// memory.MaxEntries); the error wraps memory.ErrConflict too. A poll's
// decision that meets it is not recorded: trying again changes nothing
// until a person makes room, so the module logs it and goes on.
var ErrFull = errors.New("the channel's record is full")

// full is a bound's conflict, which is ErrFull with its own text.
type full struct{ error }

func (f full) Unwrap() error        { return f.error }
func (f full) Is(target error) bool { return target == ErrFull }

// pollDecision is the proposal of a poll's decision: proposed by the
// poll's sender, for them when they are a person, whose question is then
// theirs (settle); a relayed copy, an integration's persona, an assistant
// or a service account is no person.
func (s *Service) pollDecision(ctx context.Context, o polls.Outcome, text string) (memory.Proposal, []memory.Entry, error) {
	m := o.Message
	kinds, err := s.Accounts.Kinds(ctx, []uuid.UUID{m.AuthorID})
	if err != nil {
		return memory.Proposal{}, nil, err
	}
	var person uuid.UUID
	if kinds[m.AuthorID] == identity.KindPerson && !m.Relayed() && m.Persona == nil {
		person = m.AuthorID
	}
	id := notify.DerivedID(m.ID, "memory.pollDecision", uuid.UUID{})
	in := memory.Proposal{
		ChannelID: m.ChannelID, For: person,
		Material: []memory.Material{{Origin: memory.Origin{Kind: memory.OriginMessage, ID: m.ID.String()}, Text: text, Author: person}},
		Entries:  []memory.NewEntry{{ID: id, Kind: memory.KindDecision, Text: text, MessageID: m.ID}},
	}
	now := s.Now()
	return in, []memory.Entry{{
		ID: id, ChannelID: m.ChannelID, Kind: memory.KindDecision, State: memory.StateProposed, Text: text,
		MessageID: m.ID, MessageAt: m.CreatedAt, ProposedBy: m.AuthorID, RequestedBy: person,
		By: memory.By{Kind: memory.ByPoll}, CreatedAt: now, UpdatedAt: now,
	}}, nil
}

// pollText is a decision in no one language: the question, the option
// chosen and every option's count. What does not fit is cut from the
// counts first, then from the question: the decision is the question and
// its answer.
func pollText(question string, winner chat.PollOption, options []chat.PollOption) string {
	answer := "\n→ " + winner.Label
	room := maxText - utf8.RuneCountInString(answer)
	head := clip(clip(strings.TrimSpace(question), max(room, 1))+answer, maxText)
	room = maxText - utf8.RuneCountInString(head) - 1
	if room < 2 {
		return head
	}
	counts := make([]string, len(options))
	for i, o := range options {
		counts[i] = o.Label + " " + strconv.Itoa(o.Votes)
	}
	return head + "\n" + clip(strings.Join(counts, " · "), room)
}

// clip cuts text to at most n characters, marking the cut.
func clip(text string, n int) string {
	r := []rune(text)
	if len(r) <= n {
		return text
	}
	return string(r[:n-1]) + "…"
}
