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
	// only a legal hold keeps (ADR 0023); zero for any other.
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
	polls, counts, err := s.pollsOf(ctx, slices.Collect(maps.Keys(found)))
	if err != nil {
		return err
	}
	now := s.now()
	for n := range views {
		if i, ok := found[views[n].ID]; ok {
			views[n].Interaction = viewOf(i, summaries[i.MessageID], polls, counts, member && i.May(caller), now)
		}
	}
	return nil
}

// viewOf is i as a caller sees it who may answer it while it is open
// (may): the answers, a poll's results, whether they may answer now (once,
// a poll until its time) and change their vote on a changeable poll.
func viewOf(i Interaction, sum AnswerSummary, polls map[uuid.UUID]Poll, counts map[uuid.UUID]map[string]int, may bool, now time.Time) *InteractionView {
	v := &InteractionView{Interaction: i, Answers: sum}
	open := may && !i.Closed()
	if p, ok := polls[i.MessageID]; ok {
		v.Poll = PollViewOf(p, i, counts[i.MessageID], sum)
		open = open && !p.Due(now)
		v.Poll.CanChange = open && sum.Mine != nil && p.Changeable()
	}
	v.CanAnswer = open && sum.Mine == nil
	return v
}

// pollsOf reads which of ids are polls and their counts.
func (s *Service) pollsOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Poll, map[uuid.UUID]map[string]int, error) {
	polls, err := s.store.PollsOf(ctx, ids)
	if err != nil || len(polls) == 0 {
		return nil, nil, err
	}
	counts, err := s.store.PollCounts(ctx, slices.Collect(maps.Keys(polls)))
	return polls, counts, err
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

// A poll (ADR 0038) is a message with a form: its question is the
// message's text, its form a ChoicePicker of the options that the polls
// part derives from it, so its votes are the form's answers and are
// kept, exported, erased and held as those are. The poll adds its modes,
// its times and whether its closing was told (internal/chat/polls).

// PollVotes says whether a voter may replace their vote.
type PollVotes string

// The vote modes: replaceable until the poll closes, or the first vote
// stays.
const (
	VotesChangeable PollVotes = "changeable"
	VotesFinal      PollVotes = "final"
)

// PollBallot says who sees who chose what.
type PollBallot string

// BallotOpen: every reader of the conversation sees who chose what.
const BallotOpen PollBallot = "open"

// Poll is what a poll adds to its message's interaction.
type Poll struct {
	MessageID       uuid.UUID
	Multiple        bool
	Votes           PollVotes
	Ballot          PollBallot
	ClosesAt        *time.Time
	RemindAt        *time.Time
	RecordsDecision bool
	// RemindedAt is when the reminder went, ClosedAt when poll.closed was
	// written: each happens once.
	RemindedAt *time.Time
	ClosedAt   *time.Time
}

// Due reports whether the poll's closing time has come at now: it takes
// no vote from then, whether or not the poll round closed it yet.
func (p Poll) Due(now time.Time) bool { return p.ClosesAt != nil && !now.Before(*p.ClosesAt) }

// Changeable reports whether a vote may be replaced.
func (p Poll) Changeable() bool { return p.Votes == VotesChangeable }

// NewPoll is what a message is posted with to be a poll.
type NewPoll struct {
	Options  []string
	Multiple bool
	ClosesAt *time.Time
	RemindAt *time.Time
	// Votes and Ballot take their defaults (changeable, open) when empty,
	// RecordsDecision when nil (on).
	Votes           PollVotes
	Ballot          PollBallot
	RecordsDecision *bool
}

// PollOption is one option of a poll as readers see it.
type PollOption struct {
	Value string
	Label string
	Votes int
}

// PollView is a poll as the caller sees it: its options with their
// counts, how many voted and the caller's own choice.
type PollView struct {
	Poll
	Options []PollOption
	Voters  int
	Mine    []string
	// CanChange: the caller voted and may replace the vote now; a first
	// vote goes by the form's CanAnswer.
	CanChange bool
}

// PollField and PollAction are the field and the button of a poll's
// derived form: a vote is the action PollAction with the chosen options'
// values selected in PollField.
const (
	PollField  = "choice"
	PollAction = "vote"
)

// PollViewOf is p as the caller sees it: the options of its form i with
// their counts, the voters and the caller's own vote.
func PollViewOf(p Poll, i Interaction, counts map[string]int, sum AnswerSummary) *PollView {
	v := &PollView{Poll: p, Voters: sum.Count}
	for _, c := range i.UI.Components {
		if c.Name != PollField {
			continue
		}
		for _, o := range c.Options {
			v.Options = append(v.Options, PollOption{Value: o.Value, Label: o.Label, Votes: counts[o.Value]})
		}
	}
	if sum.Mine != nil {
		v.Mine = sum.Mine.Values[PollField].Selected
	}
	return v
}

// PollStore keeps polls beside their interactions.
type PollStore interface {
	InsertPoll(ctx context.Context, p Poll) error
	// PollsOf returns the polls of those of ids that are one.
	PollsOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Poll, error)
	// PollCounts counts the votes of each option value of the polls.
	PollCounts(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]map[string]int, error)
}

// pollsForKey marks a context whose polls are posted for another person.
type pollsForKey struct{}

// PollsFor marks ctx so that the workspace's rule on who creates polls
// (PollCreation) is checked for owner, not for the caller: a workflow's
// account posts the polls of its owner, whose rights decide (ADR 0037,
// "Identity"). Only that rule moves to owner; posting in the place stays
// the caller's. Only code in the process sets it: no request carries it.
func PollsFor(ctx context.Context, owner identity.Principal) context.Context {
	return context.WithValue(ctx, pollsForKey{}, owner)
}

// MayCreatePolls is nil when rules let the poll creator of ctx (the owner
// PollsFor marked, else the caller) post polls, ErrForbidden otherwise.
func MayCreatePolls(ctx context.Context, rules identity.Workspace) error {
	creator, ok := ctx.Value(pollsForKey{}).(identity.Principal)
	if !ok {
		var err error
		if creator, err = identity.PrincipalFrom(ctx); err != nil {
			return err
		}
	}
	if rules.PollCreation != "" && !rules.PollCreation.Allows(creator) {
		return fmt.Errorf("%w: only admins create polls here", ErrForbidden)
	}
	return nil
}

// MayCreatePolls is MayCreatePolls by the workspace's rules.
func (s *Service) MayCreatePolls(ctx context.Context) error {
	rules, err := s.rules(ctx)
	if err != nil {
		return err
	}
	return MayCreatePolls(ctx, rules)
}
