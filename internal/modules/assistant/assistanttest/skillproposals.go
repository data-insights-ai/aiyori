// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistanttest

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills/proposals"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// SkillProposals is an in-memory proposals.Store; it keeps the events and
// the messages for notify of the writes that succeeded.
type SkillProposals struct {
	mu        sync.Mutex
	proposals []proposals.Proposal
	files     map[uuid.UUID][]skills.File
	events    []assistant.Event
	told      []notify.Message
}

// NewSkillProposals returns an empty store.
func NewSkillProposals() *SkillProposals {
	return &SkillProposals{files: map[uuid.UUID][]skills.File{}}
}

// Events are the events of the writes so far, oldest first.
func (s *SkillProposals) Events() []assistant.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.events)
}

// Told are the messages for notify so far, oldest first.
func (s *SkillProposals) Told() []notify.Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.told)
}

// InsertProposal implements proposals.Store.
func (s *SkillProposals) InsertProposal(_ context.Context, p proposals.Proposal, files []skills.File, told []notify.Message, ev assistant.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	// In order of creation, as the table lists them.
	s.proposals = append(s.proposals, p)
	slices.SortStableFunc(s.proposals, func(a, b proposals.Proposal) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), a.ID.Compare(b.ID))
	})
	s.files[p.ID] = slices.Clone(files)
	s.told = append(s.told, told...)
	s.events = append(s.events, ev)
	return nil
}

// Proposal implements proposals.Store.
func (s *SkillProposals) Proposal(_ context.Context, id uuid.UUID) (proposals.Proposal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.proposals, func(p proposals.Proposal) bool { return p.ID == id })
	if i < 0 {
		return proposals.Proposal{}, assistant.ErrNotFound
	}
	return s.proposals[i], nil
}

// Files implements proposals.Store.
func (s *SkillProposals) Files(_ context.Context, id uuid.UUID) ([]skills.File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return byPath(s.files[id]), nil
}

// Proposals implements proposals.Store.
func (s *SkillProposals) ProposalsFor(_ context.Context, person uuid.UUID, admin bool, limit int) ([]proposals.Proposal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := slices.DeleteFunc(slices.Clone(s.proposals), func(p proposals.Proposal) bool {
		return !slices.Contains(p.Recipients, person) && (!admin || p.Scope == skills.ScopePerson)
	})
	slices.Reverse(out)
	return out[:min(limit, len(out))], nil
}

// Pending implements proposals.Store.
func (s *SkillProposals) Pending(_ context.Context, id uuid.UUID, scope skills.Scope, owner uuid.UUID) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, p := range s.proposals {
		if (id != uuid.Nil() && p.SkillID == id) || (id == uuid.Nil() && p.SkillID == uuid.Nil() && p.Scope == scope && p.OwnerID == owner) {
			n++
		}
	}
	return n, nil
}

// DeleteProposal implements proposals.Store.
func (s *SkillProposals) DeleteProposal(_ context.Context, id uuid.UUID, ev assistant.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.proposals, func(p proposals.Proposal) bool { return p.ID == id })
	if i < 0 {
		return assistant.ErrNotFound
	}
	s.told = append(s.told, proposals.Settled(id, s.proposals[i].Recipients)...)
	s.proposals = slices.Delete(s.proposals, i, i+1)
	delete(s.files, id)
	s.events = append(s.events, ev)
	return nil
}

func proposalOf(p proposals.Proposal, person uuid.UUID) bool {
	return p.RequestedBy == person || (p.Scope == skills.ScopePerson && p.OwnerID == person)
}

// ProposalsOf implements proposals.Store.
func (s *SkillProposals) ProposalsOf(_ context.Context, person uuid.UUID) ([]proposals.Proposal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []proposals.Proposal
	for _, p := range s.proposals {
		if proposalOf(p, person) {
			out = append(out, p)
		}
	}
	return out, nil
}

// DeleteProposalsOf implements proposals.Store.
func (s *SkillProposals) DeleteProposalsOf(_ context.Context, person uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.proposals = slices.DeleteFunc(s.proposals, func(p proposals.Proposal) bool {
		if proposalOf(p, person) {
			s.told = append(s.told, proposals.Settled(p.ID, p.Recipients)...)
			delete(s.files, p.ID)
			return true
		}
		return false
	})
	return nil
}
