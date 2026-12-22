// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package polls

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Outcome is a poll as the modules that hear chat.PollClosed read it
// (memory records its decision, docs/explanation/documents-and-polls.md "Outcome"): its message, without
// text, which comes through the body reader (chat.Service.Bodies), its
// options with their counts, and of its channel whether it is end-to-end
// encrypted and the autonomy in effect there.
type Outcome struct {
	chat.Poll
	Message chat.Message
	Options []chat.PollOption
	// Voters is how many voted, people alone (Voter).
	Voters    int
	Encrypted bool
	Autonomy  identity.Autonomy
}

// Result is what a closed poll decided, the one rule memory's decision and
// a workflow's poll step read: the option with the most votes (Won), or a
// tie when several share them; neither when nobody voted, nor on a ballot
// that is not open with fewer than chat.CountsFrom voters, where the
// result would tell how each voted.
type Result struct {
	Winner chat.PollOption
	Won    bool
	Tie    bool
}

// Decide is the result of a poll of ballot whose options have their
// counts, from voters voters.
func Decide(ballot chat.PollBallot, options []chat.PollOption, voters int) Result {
	if ballot != chat.BallotOpen && voters < chat.CountsFrom {
		return Result{}
	}
	var best chat.PollOption
	tied := false
	for _, opt := range options {
		switch {
		case opt.Votes > best.Votes:
			best, tied = opt, false
		case opt.Votes == best.Votes && opt.Votes > 0:
			tied = true
		}
	}
	if best.Votes == 0 {
		return Result{}
	}
	return Result{Winner: best, Won: !tied, Tie: tied}
}

// Winner is the option with the most votes, by Decide.
func (o Outcome) Winner() (chat.PollOption, bool) {
	r := Decide(o.Ballot, o.Options, o.Voters)
	return r.Winner, r.Won
}

// Outcome reads the poll of the message, ErrNotFound for a message that
// is no poll. It checks no caller: it runs on the event, with no one
// asking; the module that asks decides who sees what it makes of it.
func (s *Service) Outcome(ctx context.Context, messageID uuid.UUID) (Outcome, error) {
	m, err := s.store.MessageByID(ctx, messageID)
	if err != nil {
		return Outcome{}, err
	}
	ids := []uuid.UUID{messageID}
	polls, err := s.store.PollsOf(ctx, ids)
	if err != nil {
		return Outcome{}, err
	}
	p, ok := polls[messageID]
	if !ok {
		return Outcome{}, chat.ErrNotFound
	}
	counts, err := s.store.PollCounts(ctx, ids)
	if err != nil {
		return Outcome{}, err
	}
	forms, err := s.store.InteractionsOf(ctx, ids)
	if err != nil {
		return Outcome{}, err
	}
	c, err := s.store.ChannelByID(ctx, m.ChannelID)
	if err != nil {
		return Outcome{}, err
	}
	w, err := s.k.Rules(ctx)
	if err != nil {
		return Outcome{}, err
	}
	var v *chat.PollView
	if p.Anonymous() {
		// Its tally as closing sealed it; open, nothing.
		tallies, err := s.store.AnonymousTallies(ctx, ids, uuid.UUID{})
		if err != nil {
			return Outcome{}, err
		}
		v = chat.AnonymousPollViewOf(p, forms[messageID], tallies[messageID])
	} else {
		sums, err := s.store.AnswerSummaries(ctx, ids, uuid.UUID{})
		if err != nil {
			return Outcome{}, err
		}
		v = chat.PollViewOf(p, forms[messageID], counts[messageID], sums[messageID])
	}
	return Outcome{Poll: p, Message: m, Options: v.Options, Voters: v.Voters, Encrypted: c.Encrypted, Autonomy: w.AutonomyOf(c.Autonomy)}, nil
}
