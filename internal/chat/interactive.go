// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// maxAnswerers bounds the people a message names as those who may answer.
const maxAnswerers = 50

// Interaction is the interactive part of a message: its UI, who may
// answer and whether it is closed. A message has at most one.
type Interaction struct {
	MessageID uuid.UUID
	UI        rich.UI
	// People may answer; empty: every member who may post in the channel.
	People []uuid.UUID
	// PerPerson: each of them answers once and the sender closes it; else
	// the first answer closes it.
	PerPerson bool
	ClosedAt  *time.Time
	UpdatedAt time.Time
	// Wake is set on an assistant's answer: an answer to it opens a new
	// answer of the assistant in the thread, as the run that showed it was
	// asked (Service.ShowInteraction).
	Wake *InteractionWake
}

// Closed reports whether the interaction takes no more answers.
func (i Interaction) Closed() bool { return i.ClosedAt != nil }

// InteractionWake is how the run that showed an interaction was asked,
// for whom and with which of their API keys (AnswerJob.KeyID), which a
// run it wakes keeps (scopes and payer).
type InteractionWake struct {
	Asked Asking
	For   uuid.UUID
	KeyID uuid.UUID
}

// NewInteraction is what a message is posted with to be answered.
type NewInteraction struct {
	UI        rich.UI
	People    []uuid.UUID
	PerPerson bool
}

// InteractionChange is what the sender changes: a new UI (nil keeps it)
// and closing it (one way).
type InteractionChange struct {
	UI    *rich.UI
	Close bool
}

// InteractionAnswer is one person's answer: the Button's action and the
// fields' values. Values are personal data: only the sender and the
// person who answered read them.
type InteractionAnswer struct {
	MessageID  uuid.UUID
	UserID     uuid.UUID
	Action     string
	Values     map[string]rich.FieldValue
	AnsweredAt time.Time
	// ReplacedAt is when a later vote on a poll replaced it, for an answer
	// only a legal hold keeps (docs/explanation/legal-holds.md); zero for any other.
	ReplacedAt time.Time
	// Kept marks an answer that left the chat, with its message or its
	// erased author, and only a legal hold keeps (records.HeldMessage).
	Kept bool
}

// Answering is what a person answers: one of the Buttons' actions with
// the fields' values, and Replace to replace their vote on a changeable
// poll.
type Answering struct {
	Action  string
	Values  map[string]rich.FieldValue
	Replace bool
}

// AnswerSummary is what readers see of a message's answers: how many,
// the newest without its values, and the caller's own.
type AnswerSummary struct {
	Count int
	Last  *InteractionAnswer
	Mine  *InteractionAnswer
}

// InteractionView is a message's interaction as the caller sees it.
type InteractionView struct {
	Interaction
	Answers AnswerSummary
	// CanAnswer: the caller may answer now without replacing an answer;
	// changing a vote is the poll's CanChange, so a client that knows only
	// forms never offers an answer the server refuses.
	CanAnswer bool
	// Poll is set when the message is a poll.
	Poll *PollView
}

// InteractionStore keeps interactions and their answers.
type InteractionStore interface {
	InsertInteraction(ctx context.Context, i Interaction) error
	// InteractionsOf returns the interactions of those of ids that have one.
	InteractionsOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Interaction, error)
	// AnswerSummaries sums up the answers of those of ids that have any,
	// with the caller's own.
	AnswerSummaries(ctx context.Context, ids []uuid.UUID, caller uuid.UUID) (map[uuid.UUID]AnswerSummary, error)
	// DeleteInteraction removes a message's interaction and its answers.
	DeleteInteraction(ctx context.Context, messageID uuid.UUID) error
}

// Checked returns n with its people deduplicated, after checking it.
func (n NewInteraction) Checked() (NewInteraction, error) {
	if err := n.UI.Check(); err != nil {
		return NewInteraction{}, err
	}
	people := slices.Clone(n.People)
	slices.SortFunc(people, uuid.UUID.Compare)
	people = slices.Compact(people)
	if len(people) > maxAnswerers || slices.Contains(people, uuid.UUID{}) {
		return NewInteraction{}, fmt.Errorf("%w: people: at most %d accounts", ErrInvalidInput, maxAnswerers)
	}
	n.People = people
	return n, nil
}

// May reports whether userID is one of those who may answer. An
// assistant's form wakes it with the scopes and payer of the person who
// asked it, so only that person answers it: anyone else would act with
// their rights.
func (i Interaction) May(userID uuid.UUID) bool {
	if i.Wake != nil {
		return userID == i.Wake.For
	}
	return len(i.People) == 0 || slices.Contains(i.People, userID)
}

// InteractionEvent tells readers that a message's interaction changed.
func InteractionEvent(t EventType, m Message, userID uuid.UUID) Event {
	ev := MessageEvent(t, m)
	ev.UserID = userID
	return ev
}

// withInteractions adds their interactions to listed messages that are
// not deleted, as the caller sees them.
func (s *Service) withInteractions(ctx context.Context, c Channel, views []MessageView) error {
	var ids []uuid.UUID
	for _, v := range views {
		if !v.Deleted() {
			ids = append(ids, v.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	found, err := s.store.InteractionsOf(ctx, ids)
	if err != nil || len(found) == 0 {
		return err
	}
	var caller uuid.UUID
	if p, err := identity.PrincipalFrom(ctx); err == nil {
		caller = p.UserID
	}
	summaries, err := s.store.AnswerSummaries(ctx, slices.Collect(maps.Keys(found)), caller)
	if err != nil {
		return err
	}
	member, err := s.postsIn(ctx, c, caller)
	if err != nil {
		return err
	}
	polls, err := s.pollsOf(ctx, slices.Collect(maps.Keys(found)), caller)
	if err != nil {
		return err
	}
	now := s.now()
	for n := range views {
		if i, ok := found[views[n].ID]; ok {
			views[n].Interaction = viewOf(i, summaries[i.MessageID], polls, member && i.May(caller), now)
		}
	}
	return nil
}

// viewOf is i as a caller sees it who may answer it while it is open
// (may): the answers, a poll's results, whether they may answer now (once,
// a poll until its time) and change their vote on a changeable poll.
func viewOf(i Interaction, sum AnswerSummary, polls pollData, may bool, now time.Time) *InteractionView {
	v := &InteractionView{Interaction: i, Answers: sum}
	open := may && !i.Closed()
	voted := sum.Mine != nil
	if p, ok := polls.polls[i.MessageID]; ok {
		if p.Anonymous() {
			// No answer names a voter: readers see the voters as last shown,
			// the caller whether they voted, never what or when.
			t := polls.tallies[i.MessageID]
			v.Answers, voted = AnswerSummary{Count: t.Voters}, t.Voted
			v.Poll = AnonymousPollViewOf(p, i, t)
		} else {
			v.Poll = PollViewOf(p, i, polls.counts[i.MessageID], sum)
		}
		open = open && !p.Due(now)
		v.Poll.CanChange = open && voted && p.Changeable()
	}
	v.CanAnswer = open && !voted
	return v
}

// pollData is what pollsOf reads: the polls, an open poll's counts and an
// anonymous poll's tally, by message.
type pollData struct {
	polls   map[uuid.UUID]Poll
	counts  map[uuid.UUID]map[string]int
	tallies map[uuid.UUID]Tally
}

// pollsOf reads which of ids are polls with their counts, as caller sees
// them.
func (s *Service) pollsOf(ctx context.Context, ids []uuid.UUID, caller uuid.UUID) (pollData, error) {
	var out pollData
	polls, err := s.store.PollsOf(ctx, ids)
	if err != nil || len(polls) == 0 {
		return out, err
	}
	out.polls = polls
	var open, anonymous []uuid.UUID
	for id, p := range polls {
		if p.Anonymous() {
			anonymous = append(anonymous, id)
		} else {
			open = append(open, id)
		}
	}
	if len(open) > 0 {
		if out.counts, err = s.store.PollCounts(ctx, open); err != nil {
			return out, err
		}
	}
	if len(anonymous) > 0 {
		out.tallies, err = s.store.AnonymousTallies(ctx, anonymous, caller)
	}
	return out, err
}

// postsIn reports whether userID is a member of the writable channel c.
func (s *Service) postsIn(ctx context.Context, c Channel, userID uuid.UUID) (bool, error) {
	if Writable(c) != nil || userID == (uuid.UUID{}) {
		return false, nil
	}
	_, err := s.store.Member(ctx, c.ID, userID)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}
