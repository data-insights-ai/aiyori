// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills/proposals"
)

// proposalsCases are what a proposals.Store holds of the skills the
// assistants propose.
var proposalsCases = cases{
	{"a proposal is stored with its files and read back", storedProposals},
	{"a person's and an admin's proposals are listed newest first", proposalsFor},
	{"the pending proposals are counted per skill or new skill", pendingProposals},
	{"a proposal is deleted, a person's together", deletedProposals},
}

// propose stores a proposal of a new skill named name of scope and owner
// at minute, told to recipients.
func propose(t *testing.T, s Stores, scope skills.Scope, owner uuid.UUID, name string, minute int, recipients ...uuid.UUID) proposals.Proposal {
	t.Helper()
	files := skillFiles(name)
	p := proposals.Proposal{
		ID: uuid.NewV7(), Scope: scope, OwnerID: owner, Name: name, Digest: skills.Digest(files), Size: 7, Reason: "Asked twice.",
		AssistantID: uuid.NewV7(), RequestedBy: uuid.NewV7(), RunID: uuid.NewV7(), Recipients: append([]uuid.UUID{}, recipients...), CreatedAt: at(minute),
	}
	if err := s.Proposals.InsertProposal(t.Context(), p, files, nil, proposalEvent(p)); err != nil {
		t.Fatal(err)
	}
	return p
}

func proposalEvent(p proposals.Proposal) assistant.Event {
	return assistant.Event{Type: assistant.SkillProposalUpdated, ID: p.ID, Topics: nil}
}

func proposalIDs(list []proposals.Proposal) []uuid.UUID {
	out := make([]uuid.UUID, len(list))
	for i, p := range list {
		out[i] = p.ID
	}
	return out
}

func storedProposals(t *testing.T, s Stores) {
	ctx, ada := t.Context(), uuid.NewV7()
	fresh := propose(t, s, skills.ScopePerson, ada, "summarize", 1, ada)
	got := must(s.Proposals.Proposal(ctx, fresh.ID))(t)
	if got.SkillID != (uuid.UUID{}) || got.Scope != skills.ScopePerson || got.OwnerID != ada || got.Name != "summarize" || got.BaseDigest != "" ||
		got.Digest != fresh.Digest || got.Size != 7 || got.Reason != "Asked twice." || got.AssistantID != fresh.AssistantID || got.RequestedBy != fresh.RequestedBy ||
		got.RunID != fresh.RunID || !sameIDs(got.Recipients, []uuid.UUID{ada}) || !got.CreatedAt.Equal(at(1)) {
		t.Errorf("a new skill's proposal: %+v", got)
	}
	files := must(s.Proposals.Files(ctx, fresh.ID))(t)
	if len(files) != 2 || files[0].Path != "SKILL.md" || files[1].Path != "scripts/run.sh" {
		t.Errorf("its files by path: %+v", files)
	}
	skill := insertSkill(t, s, skills.ScopeOrganization, uuid.UUID{}, "translate")
	change := proposals.Proposal{
		ID: uuid.NewV7(), SkillID: skill.ID, Scope: skills.ScopeOrganization, Name: "translate",
		BaseDigest: skill.Digest, Digest: skills.Digest(skillFiles("better")), Reason: "Better.",
		AssistantID: uuid.NewV7(), RunID: uuid.NewV7(), Recipients: []uuid.UUID{}, CreatedAt: at(2),
	}
	if err := s.Proposals.InsertProposal(ctx, change, skillFiles("better"), nil, proposalEvent(change)); err != nil {
		t.Fatal(err)
	}
	if got := must(s.Proposals.Proposal(ctx, change.ID))(t); got.SkillID != skill.ID || got.BaseDigest != skill.Digest || got.OwnerID != (uuid.UUID{}) ||
		got.RequestedBy != (uuid.UUID{}) || len(got.Recipients) != 0 {
		t.Errorf("a change's proposal nobody asked for: %+v", got)
	}
	if _, err := s.Proposals.Proposal(ctx, uuid.NewV7()); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("an unknown proposal: %v", err)
	}
}

func proposalsFor(t *testing.T, s Stores) {
	ctx, ada, bob, admin := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	late := propose(t, s, skills.ScopeChannel, uuid.NewV7(), "late", 5, ada)
	early := propose(t, s, skills.ScopeChannel, uuid.NewV7(), "early", 1, ada, bob)
	personal := propose(t, s, skills.ScopePerson, bob, "personal", 3, bob)
	org := propose(t, s, skills.ScopeOrganization, uuid.UUID{}, "org", 4)
	if got := proposalIDs(must(s.Proposals.ProposalsFor(ctx, ada, false, 10))(t)); !equalIDs(got, late.ID, early.ID) {
		t.Errorf("ada's, newest first: %v", got)
	}
	if got := proposalIDs(must(s.Proposals.ProposalsFor(ctx, bob, false, 10))(t)); !equalIDs(got, personal.ID, early.ID) {
		t.Errorf("bob's: %v", got)
	}
	if got := proposalIDs(must(s.Proposals.ProposalsFor(ctx, admin, true, 10))(t)); !equalIDs(got, late.ID, org.ID, early.ID) {
		t.Errorf("an admin's, no person's skill: %v", got)
	}
	if got := proposalIDs(must(s.Proposals.ProposalsFor(ctx, admin, true, 2))(t)); !equalIDs(got, late.ID, org.ID) {
		t.Errorf("an admin's, at most two: %v", got)
	}
}

func pendingProposals(t *testing.T, s Stores) {
	ctx, ada := t.Context(), uuid.NewV7()
	skill := insertSkill(t, s, skills.ScopePerson, ada, "translate")
	for _, name := range []string{"one", "two"} {
		propose(t, s, skills.ScopePerson, ada, name, 1)
	}
	propose(t, s, skills.ScopePerson, uuid.NewV7(), "elsewhere", 1)
	propose(t, s, skills.ScopeOrganization, uuid.UUID{}, "org", 1)
	change := proposals.Proposal{
		ID: uuid.NewV7(), SkillID: skill.ID, Scope: skills.ScopePerson, OwnerID: ada, Name: "translate",
		BaseDigest: skill.Digest, Digest: skills.Digest(skillFiles("better")), Reason: "Better.",
		AssistantID: uuid.NewV7(), RunID: uuid.NewV7(), Recipients: []uuid.UUID{ada}, CreatedAt: at(2),
	}
	if err := s.Proposals.InsertProposal(ctx, change, skillFiles("better"), nil, proposalEvent(change)); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name  string
		id    uuid.UUID
		scope skills.Scope
		owner uuid.UUID
		want  int
	}{
		{"ada's new skills", uuid.UUID{}, skills.ScopePerson, ada, 2},
		{"the organization's new skills", uuid.UUID{}, skills.ScopeOrganization, uuid.UUID{}, 1},
		{"the skill's changes", skill.ID, skills.ScopePerson, ada, 1},
		{"an unknown skill's", uuid.NewV7(), skills.ScopePerson, ada, 0},
	} {
		if got := must(s.Proposals.Pending(ctx, c.id, c.scope, c.owner))(t); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}

func deletedProposals(t *testing.T, s Stores) {
	ctx, ada := t.Context(), uuid.NewV7()
	gone := propose(t, s, skills.ScopeOrganization, uuid.UUID{}, "gone", 1, ada)
	if err := s.Proposals.DeleteProposal(ctx, gone.ID, proposalEvent(gone)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Proposals.Proposal(ctx, gone.ID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("deleted: %v", err)
	}
	if got := must(s.Proposals.Files(ctx, gone.ID))(t); len(got) != 0 {
		t.Errorf("its files: %+v", got)
	}
	if err := s.Proposals.DeleteProposal(ctx, gone.ID, proposalEvent(gone)); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("deleted again: %v", err)
	}
	ownSkill := propose(t, s, skills.ScopePerson, ada, "own", 3)
	asked := propose(t, s, skills.ScopeChannel, uuid.NewV7(), "asked", 2)
	asked.RequestedBy = ada
	asked.ID = uuid.NewV7()
	if err := s.Proposals.InsertProposal(ctx, asked, skillFiles("asked"), nil, proposalEvent(asked)); err != nil {
		t.Fatal(err)
	}
	other := propose(t, s, skills.ScopeChannel, uuid.NewV7(), "other", 1, ada)
	if got := proposalIDs(must(s.Proposals.ProposalsOf(ctx, ada))(t)); !equalIDs(got, asked.ID, ownSkill.ID) {
		t.Errorf("ada's, oldest first: %v", got)
	}
	if err := s.Proposals.DeleteProposalsOf(ctx, ada); err != nil {
		t.Fatal(err)
	}
	if got := must(s.Proposals.ProposalsOf(ctx, ada))(t); len(got) != 0 {
		t.Errorf("ada's after: %v", proposalIDs(got))
	}
	if _, err := s.Proposals.Proposal(ctx, other.ID); err != nil {
		t.Errorf("one ada was only told of: %v", err)
	}
}
