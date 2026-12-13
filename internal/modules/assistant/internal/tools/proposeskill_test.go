// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// writers names who may write a skill (by id) or a scope's new skills.
type writers struct {
	skills map[uuid.UUID][]uuid.UUID
	scopes map[string][]uuid.UUID
}

func (writers) ProposeSkill(context.Context, runs.SkillProposal) (runs.ProposedSkill, error) {
	return runs.ProposedSkill{}, nil
}

func (w writers) Recipients(_ context.Context, in runs.SkillProposal) ([]uuid.UUID, error) {
	if in.SkillID != uuid.Nil() {
		return w.skills[in.SkillID], nil
	}
	return w.scopes[in.Scope], nil
}

func scopesOffered(t *testing.T, tool Tool) []any {
	t.Helper()
	props, _ := tool.Spec.Schema["properties"].(map[string]any)
	scope, _ := props["scope"].(map[string]any)
	enum, _ := scope["enum"].([]any)
	return enum
}

// A proposal may carry the conversation to whoever may write the skill:
// a new skill is offered only where every writer reads the conversation
// or the asker writes it, and a call asks the person first when one who
// is told does not read it, and after any tool result.
func TestAProposalReachesOnlyReadersUnlessThePersonSaysYes(t *testing.T) {
	asker, member, outsider := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	channel, helper, card := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	w := writers{
		skills: map[uuid.UUID][]uuid.UUID{card: {member, outsider}},
		scopes: map[string][]uuid.UUID{"channel": {member}, "assistant": {outsider}, "organization": {outsider}},
	}
	run := ToolRun{RequestedBy: asker, Reads: func(id uuid.UUID) bool { return id == asker || id == member }, Chain: offersAll{}}
	scopes := runs.SkillScopes{ChannelID: channel, AssistantID: helper}
	set := map[string]Tool{}
	run.Tools = set
	offerProposals(t.Context(), w, scopes, run, []runs.SkillCard{{ID: card, Name: "notes"}})
	tool, ok := set[ProposeSkillTool]
	if !ok || !tool.ConfirmAfterResult {
		t.Fatalf("offered %+v", tool)
	}
	if got := scopesOffered(t, tool); !slices.Equal(got, []any{"channel"}) {
		t.Errorf("scopes %v, want only the channel", got)
	}
	files := []any{map[string]any{"path": "SKILL.md", "content": "x"}}
	for _, c := range []struct {
		input   map[string]any
		confirm bool
	}{
		{map[string]any{"scope": "channel", "files": files, "reason": "r"}, false},
		{map[string]any{"skill": "notes", "files": files, "reason": "r"}, true},
	} {
		p, err := tool.Prepare(t.Context(), &runs.ToolCall{Input: c.input})
		if err != nil || p.Confirm != c.confirm {
			t.Errorf("%v: confirm %v, %v; want %v", c.input, p.Confirm, err, c.confirm)
		}
	}
	// The asker writes the organization's skills: offered, and asking
	// first, as other admins are told too.
	w.scopes["organization"] = []uuid.UUID{asker, outsider}
	set = map[string]Tool{}
	run.Tools = set
	offerProposals(t.Context(), w, scopes, run, nil)
	if got := scopesOffered(t, set[ProposeSkillTool]); !slices.Equal(got, []any{"channel", "organization"}) {
		t.Errorf("scopes of an admin %v", got)
	}
	p, err := set[ProposeSkillTool].Prepare(t.Context(), &runs.ToolCall{Input: map[string]any{"scope": "organization", "files": files, "reason": "r"}})
	if err != nil || !p.Confirm {
		t.Errorf("organization: confirm %v, %v", p.Confirm, err)
	}
	// Where nobody but outsiders writes and the run reads no card,
	// nothing is offered.
	set = map[string]Tool{}
	w.scopes = map[string][]uuid.UUID{"assistant": {outsider}, "organization": {outsider}}
	run.Tools = set
	offerProposals(t.Context(), w, runs.SkillScopes{AssistantID: helper}, run, nil)
	if _, ok := set[ProposeSkillTool]; ok {
		t.Error("offered with no scope to propose for")
	}
}
