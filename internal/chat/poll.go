// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat

import (
	"context"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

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
// BallotAnonymous: nobody sees who chose what; the poll keeps that a
// person voted and the choice apart from it (internal/chat/polls).
const (
	BallotOpen      PollBallot = "open"
	BallotAnonymous PollBallot = "anonymous"
)

// CountsFrom is how many must have voted on an anonymous poll for its
// counts to show at closing; before closing none show (ADR 0038).
const CountsFrom = 3

// Anonymous reports whether nobody may see who chose what.
func (p Poll) Anonymous() bool { return p.Ballot == BallotAnonymous }

// Tally is what readers see of an anonymous poll: nothing while it is
// open; at closing how many voted and, where CountsFrom did, the counts;
// and whether the caller voted.
type Tally struct {
	Voters      int
	Counts      map[string]int
	CountsShown bool
	Voted       bool
}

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
	// Mine is the caller's own choice on an open poll; an anonymous poll
	// shows nobody a choice, so nothing that reads as the caller (a key, a
	// tool reading as its owner, a kept answer) carries one.
	Mine []string
	// Voted: the caller voted.
	Voted bool
	// CanChange: the caller voted and may replace the vote now; a first
	// vote goes by the form's CanAnswer.
	CanChange bool
	// CountsShown is false on an anonymous poll while it is open (its
	// counts and voters read 0) and, closed, where fewer than CountsFrom
	// voted (its counts read 0).
	CountsShown bool
	// Linkable: an anonymous poll not closed yet, whose voters and choices
	// someone with the database and SECRETS_KEK could link until then.
	Linkable bool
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
	v := &PollView{Poll: p, Voters: sum.Count, Options: optionsOf(i, counts), Voted: sum.Mine != nil, CountsShown: true}
	if sum.Mine != nil {
		v.Mine = sum.Mine.Values[PollField].Selected
	}
	return v
}

// AnonymousPollViewOf is the anonymous poll p as the caller sees it: the
// tally closing showed, whether they voted, never what.
func AnonymousPollViewOf(p Poll, i Interaction, t Tally) *PollView {
	return &PollView{
		Poll: p, Voters: t.Voters, Options: optionsOf(i, t.Counts), Voted: t.Voted,
		CountsShown: t.CountsShown, Linkable: p.ClosedAt == nil,
	}
}

// optionsOf are the options of the poll's form i with their counts.
func optionsOf(i Interaction, counts map[string]int) []PollOption {
	var out []PollOption
	for _, c := range i.UI.Components {
		if c.Name != PollField {
			continue
		}
		for _, o := range c.Options {
			out = append(out, PollOption{Value: o.Value, Label: o.Label, Votes: counts[o.Value]})
		}
	}
	return out
}

// PollStore keeps polls beside their interactions.
type PollStore interface {
	// InsertPoll stores p; an anonymous one with, when its votes are
	// changeable, a new secret its choices are filed under.
	InsertPoll(ctx context.Context, p Poll) error
	// PollsOf returns the polls of those of ids that are one.
	PollsOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Poll, error)
	// PollCounts counts the votes of each option value of the polls.
	PollCounts(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]map[string]int, error)
	// AnonymousTallies returns the tallies of the anonymous polls among
	// ids, with whether caller voted.
	AnonymousTallies(ctx context.Context, ids []uuid.UUID, caller uuid.UUID) (map[uuid.UUID]Tally, error)
	// AnonymousPollHasVotes reports whether someone voted on the
	// anonymous poll of messageID, not who.
	AnonymousPollHasVotes(ctx context.Context, messageID uuid.UUID) (bool, error)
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
