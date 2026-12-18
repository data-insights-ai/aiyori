// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
)

// toNewPoll is the poll a message is posted with; nil without one. The
// polls part checks it (polls.Prepare).
func toNewPoll(in *api.NewPoll) *chat.NewPoll {
	if in == nil {
		return nil
	}
	out := &chat.NewPoll{
		Options: in.Options, Multiple: in.Multiple != nil && *in.Multiple,
		ClosesAt: in.ClosesAt, RemindAt: in.RemindAt, RecordsDecision: in.RecordsDecision,
	}
	if in.Votes != nil {
		out.Votes = chat.PollVotes(*in.Votes)
	}
	if in.Ballot != nil {
		out.Ballot = chat.PollBallot(*in.Ballot)
	}
	return out
}

// toPoll is a poll as the caller sees it, for the API; nil for a message
// that is no poll.
func toPoll(v *chat.PollView) *api.Poll {
	if v == nil {
		return nil
	}
	out := &api.Poll{
		Multiple: v.Multiple, Votes: api.PollVotes(v.Votes), Ballot: api.PollBallot(v.Ballot),
		ClosesAt: v.ClosesAt, RemindAt: v.RemindAt, RecordsDecision: v.RecordsDecision, Voters: v.Voters,
		CanChange: v.CanChange, Options: make([]api.PollOption, len(v.Options)), Voted: v.Voted, CountsShown: v.CountsShown,
	}
	for i, o := range v.Options {
		out.Options[i] = api.PollOption{Value: o.Value, Label: o.Label, Votes: o.Votes}
	}
	if v.Mine != nil {
		out.MyChoice = &v.Mine
	}
	if v.Anonymous() {
		out.Linkable = &v.Linkable
	}
	return out
}
