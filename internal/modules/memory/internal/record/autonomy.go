// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package record

import (
	"context"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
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
	if in.Propose || !forNobody && !s.mayPost(ctx, entries[0].RequestedBy, in.ChannelID) {
		autonomy = identity.AutonomyPropose
	}
	var material []memory.Material
	var err error
	resolved := false
	trusted := s.posters(ctx, in.ChannelID)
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
		if !resolved && len(memory.ForeignInput(e.Text, owner, nil, trusted)) > 0 {
			if material, err = s.resolved(ctx, in.ChannelID, in.Material); err != nil {
				return err
			}
			resolved = true
		}
		e.Foreign = memory.ForeignInput(e.Text, owner, material, trusted)
		e.Acting = autonomy == identity.AutonomyAct && len(e.Foreign) == 0
	}
	return nil
}

// resolved is material with each message read again as the caller: its
// current text, and its author only when a person wrote it here, never a
// relayed copy, an integration's persona, an assistant or a service
// account. A message the caller cannot read carries nothing.
//
// Each origin keeps only what every reader of the channel may see, since
// the entry names it to them, in exports and to assistants: a message of
// the channel its id, anything else its kind alone. A run reads beyond
// the channel (another channel's message or file through the asker's
// access, a private connector's result, a workflow's step), and its id or
// name would tell the channel's readers of something they cannot open.
func (s *Service) resolved(ctx context.Context, channelID uuid.UUID, material []memory.Material) ([]memory.Material, error) {
	out := slices.Clone(material)
	at := map[uuid.UUID][]int{}
	var ids []uuid.UUID
	for i, m := range out {
		out[i].Origin = memory.Origin{Kind: m.Origin.Kind}
		if m.Origin.Kind != memory.OriginMessage {
			continue
		}
		out[i].Text, out[i].Author = "", uuid.UUID{}
		id, err := uuid.Parse(m.Origin.ID)
		if err != nil {
			continue
		}
		if _, seen := at[id]; !seen {
			ids = append(ids, id)
		}
		at[id] = append(at[id], i)
	}
	for chunk := range slices.Chunk(ids, chat.MaxMessagesByID) {
		views, _, err := s.Chat.MessagesByID(ctx, chunk)
		if err != nil {
			return nil, err
		}
		for _, v := range views {
			read := readAgain(v, channelID)
			for _, i := range at[v.ID] {
				out[i] = read
			}
		}
	}
	return out, nil
}

// readAgain is a message of a run's material as resolved reads it.
func readAgain(v chat.MessageView, channelID uuid.UUID) memory.Material {
	m := memory.Material{Origin: memory.Origin{Kind: memory.OriginMessage}, Text: v.Markdown}
	if v.ChannelID == channelID {
		m.Origin.ID = v.ID.String()
	}
	if v.AuthorKind == identity.KindPerson && !v.Relayed() && v.Persona == nil && !v.Deleted() {
		m.Author = v.AuthorID
	}
	return m
}

// posters says whether a text's author is a person who may post in the
// channel now, each author asked once: what they wrote is no foreign
// input.
func (s *Service) posters(ctx context.Context, channelID uuid.UUID) func(memory.Material) bool {
	known := map[uuid.UUID]bool{}
	return func(m memory.Material) bool {
		if m.Author == (uuid.UUID{}) {
			return false
		}
		if may, ok := known[m.Author]; ok {
			return may
		}
		may := s.mayPost(ctx, m.Author, channelID)
		known[m.Author] = may
		return may
	}
}

// mayPost reports whether the account is a person who may post in the
// channel as they sign in now; nobody, and any failure, counts as no.
func (s *Service) mayPost(ctx context.Context, userID, channelID uuid.UUID) bool {
	if userID == (uuid.UUID{}) {
		return false
	}
	kinds, err := s.Accounts.Kinds(ctx, []uuid.UUID{userID})
	if err != nil || kinds[userID] != identity.KindPerson {
		return false
	}
	p, err := s.Accounts.PrincipalOf(ctx, userID, uuid.UUID{})
	if err != nil {
		return false
	}
	return s.Chat.CanPost(identity.WithPrincipal(ctx, p), channelID, chat.NewMessage{}) == nil
}
