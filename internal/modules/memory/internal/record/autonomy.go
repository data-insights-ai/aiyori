// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package record

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/foreign"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// byOf is what proposes as by: an assistant with its answer's run, a
// workflow's account with its workflow run, else a person (a person, an
// outside agent with a key, an integration's account), whose entries wait
// for a person as before.
func (s *Service) byOf(ctx context.Context, by uuid.UUID, in memory.Proposal) (memory.By, error) {
	kinds, err := s.Accounts.Kinds(ctx, []uuid.UUID{by})
	if err != nil {
		return memory.By{}, err
	}
	switch k := kinds[by]; {
	case k == identity.KindAssistant:
		return memory.By{Kind: memory.ByAssistant, RunID: in.RunID}, nil
	case k != identity.KindPerson && in.WorkflowRunID != (uuid.UUID{}):
		return memory.By{Kind: memory.ByWorkflow, RunID: in.WorkflowRunID}, nil
	}
	return memory.By{Kind: memory.ByPerson}, nil
}

// decide marks which of automation's entries count at once: in a channel
// that acts (and for a workflow that does not propose itself), each that
// carries no foreign input. Every entry names its foreign input, which
// makes it a proposal in any channel (docs/explanation/documents-and-polls.md, "Foreign input does not
// act unseen"). A person's entries are proposals, as before.
func (s *Service) decide(ctx context.Context, in memory.Proposal, by memory.By, entries []memory.Entry) error {
	if by.Kind == memory.ByPerson {
		return nil
	}
	autonomy, err := s.Chat.Autonomy(ctx, in.ChannelID)
	if err != nil {
		return err
	}
	return s.settle(ctx, in, by, autonomy, entries)
}

// settle is decide in a channel of the autonomy given: also for a poll's
// decision, which no caller reads (pollDecision).
func (s *Service) settle(ctx context.Context, in memory.Proposal, by memory.By, autonomy identity.Autonomy, entries []memory.Entry) error {
	// Automation acts for a person, within what they may do: for nobody
	// (an observer's run), or for one who may no longer post here (left,
	// disabled, a reader), it only proposes. A poll's decision is its
	// voters'; only a person's poll acts for its sender, who must still
	// post here.
	forNobody := by.Kind == memory.ByPoll && entries[0].RequestedBy == (uuid.UUID{})
	if in.Propose || !forNobody && !s.judge().MayPost(ctx, entries[0].RequestedBy, in.ChannelID) {
		autonomy = identity.AutonomyPropose
	}
	var material []memory.Material
	var err error
	resolved := false
	trusted := s.judge().Posters(ctx, in.ChannelID)
	if by.Kind == memory.ByPoll {
		// A poll's question is its sender's alone: a person's counts as
		// theirs, anything else's carries foreign input in every URL and
		// mention, with no run's material compared (docs/explanation/documents-and-polls.md, "Outcome").
		material, resolved = in.Material, true
		trusted = func(m memory.Material) bool { return m.Author != (uuid.UUID{}) }
	}
	for i := range entries {
		e := &entries[i]
		owner := e.OwnerID
		if in.Entries[i].OwnerByPerson {
			owner = uuid.UUID{}
		}
		// The material is read only for an entry that has something to
		// compare: most have no URL, mention or chosen owner.
		if !resolved && len(foreign.Find(e.Text, owner, nil, trusted)) > 0 {
			if material, err = s.judge().Resolved(ctx, in.ChannelID, in.Material); err != nil {
				return err
			}
			resolved = true
		}
		e.Foreign = foreign.Find(e.Text, owner, material, trusted)
		e.Acting = autonomy == identity.AutonomyAct && len(e.Foreign) == 0
	}
	return nil
}

// judge says whose texts the channel trusts.
func (s *Service) judge() foreign.Judge { return foreign.Judge{Chat: s.Chat, Accounts: s.Accounts} }
