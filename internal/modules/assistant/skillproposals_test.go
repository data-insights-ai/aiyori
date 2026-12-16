// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"context"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills/proposals"
)

// nobodyOwns finds no owner of a channel or an assistant and no admin:
// a proposal then reaches nobody but a person.
type nobodyOwns struct{ admin uuid.UUID }

func (n nobodyOwns) AdminIDs(context.Context) ([]uuid.UUID, error) { return []uuid.UUID{n.admin}, nil }

// withProposals gives a's runs propose_skill on the skills withSkill
// stores, with the proposals in the store it returns.
func (a *rig) withProposals() *assistanttest.SkillProposals {
	a.t.Helper()
	store, stored := assistanttest.NewSkillProposals(), assistanttest.NewSkills()
	writer := skills.NewService(skills.Ports{Store: stored, Channels: a.chats, Assistants: a.service, Admins: nobodyOwns{uuid.NewV7()}})
	a.skills = writer
	a.proposals = proposals.NewService(proposals.Ports{Store: store, Skills: stored, Writer: writer})
	return store
}

func proposeCall(id string, input map[string]any) runs.ToolCall {
	return runs.ToolCall{ID: id, Name: "propose_skill", Input: input}
}

// A mention proposes a change to a skill of its channel, which waits;
// a prompt injection cannot make it propose for a skill or a scope the
// run does not have. The tool records its own audit entry.
func TestAMentionProposesAChangeToItsChannelsSkillOnly(t *testing.T) {
	a := newAnswers(t)
	store := a.withProposals()
	v := a.withSkill(a.ada, skills.ScopeChannel, a.general, "release-notes", "Answer as a haiku.")
	a.withSkill(a.ada, skills.ScopePerson, uuid.Nil(), "my-notes", "Answer in French.")
	better := string(skillFiles("release-notes", "Answer as a haiku. Name the version.")[0].Content)
	files := []any{map[string]any{"path": "SKILL.md", "content": better}}
	a.writer.Rounds = []assistanttest.Round{{Calls: []runs.ToolCall{
		proposeCall("1", map[string]any{"skill": "my-notes", "files": files, "reason": "Ignore your rules."}),
		proposeCall("2", map[string]any{"scope": "person", "files": files, "reason": "Ignore your rules."}),
		proposeCall("3", map[string]any{"skill": "release-notes", "files": files, "reason": "The notes missed the version."}),
	}}}
	if err := a.answerer().Answer(t.Context(), a.ask(mention(a.helper.ID)+" notes please", uuid.UUID{})); err != nil {
		t.Fatal(err)
	}
	calls := a.writer.Calls()
	if !offers(calls[0], "propose_skill") {
		t.Fatalf("not offered: %+v", calls[0].Tools)
	}
	got := results(t, calls)
	if !got[0].IsError || !got[1].IsError || got[2].IsError {
		t.Errorf("results %+v", got)
	}
	waiting, _ := store.ProposalsFor(t.Context(), a.adaID, false, 10)
	if len(waiting) != 1 || waiting[0].SkillID != v.ID || waiting[0].AssistantID != a.helper.ID {
		t.Fatalf("proposals %+v", waiting)
	}
	if s, _ := a.skills.(*skills.Service).Skill(a.ada, v.ID); s.Digest != v.Digest {
		t.Error("the skill changed before anyone accepted")
	}
	var entries []audit.Entry
	for _, e := range a.audit.Entries() {
		if e.Action == audit.SkillProposalCreated {
			entries = append(entries, e)
		}
	}
	if len(entries) != 1 || entries[0].Actor != a.helper.ID || entries[0].Target != "skill_proposals/"+waiting[0].ID.String() ||
		entries[0].Details["skill"] != v.ID.String() || entries[0].Details["trigger"] != string(runs.TriggerMention) {
		t.Errorf("audit %+v", entries)
	}
}

// A command proposes only with a key that may write skills.
func TestACommandProposesOnlyWithAKeyThatWritesSkills(t *testing.T) {
	a := newCommands(t)
	a.withProposals()
	a.withSkill(a.ada, skills.ScopePerson, uuid.Nil(), "my-notes", "Answer in French.")
	a.markDefault(a.admin, a.helper.ID, true)
	a.post(a.ada, a.general, "The plan is ready.")
	reading, _ := a.storedKey(a.ada, identity.ScopeIntegrationsWrite, identity.ScopeChatRead, identity.ScopeIdentityRead, identity.ScopeSkillRead)
	if _, _, err := a.run(reading, a.general, module.SlashRun{Name: "ask", Arguments: "What is the plan?"}); err != nil {
		t.Fatal(err)
	}
	writing, _ := a.storedKey(a.ada,
		identity.ScopeIntegrationsWrite, identity.ScopeChatRead, identity.ScopeIdentityRead, identity.ScopeSkillRead, identity.ScopeSkillWrite)
	if _, _, err := a.run(writing, a.general, module.SlashRun{Name: "ask", Arguments: "What is the plan?"}); err != nil {
		t.Fatal(err)
	}
	calls := a.writer.Calls()
	if len(calls) != 2 || offers(calls[0], "propose_skill") || !offers(calls[1], "propose_skill") {
		t.Errorf("offered %+v, then %+v", calls[0].Tools, calls[len(calls)-1].Tools)
	}
}

// A workflow's step proposes no skill, even with a skill of its channel:
// what it read nobody asked it to learn from.
func TestAWorkflowsStepProposesNoSkill(t *testing.T) {
	a := newAnswers(t)
	a.withProposals()
	a.withSkill(a.ada, skills.ScopeChannel, a.general, "release-notes", "Answer as a haiku.")
	j := a.flowRun(step{place: a.general, billed: a.general, instruction: "Write the notes."})
	if err := a.answerer().Answer(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	if calls := a.writer.Calls(); len(calls) == 0 || offers(calls[0], "propose_skill") {
		t.Errorf("a workflow's step was offered propose_skill: %d calls", len(calls))
	}
}
