// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
)

// skillsCases are what a skills.Store holds of the skills and their files.
var skillsCases = cases{
	{"a skill is stored with its files, one name per owner", storedSkills},
	{"a replaced skill keeps its approval, and is used only while it holds", replacedSkills},
	{"the skills are listed by scope and owner, by name", listedSkills},
	{"a skill is deleted with its files", deletedSkills},
	{"a connector's skills are found by source and deleted together", sourcedSkills},
}

// skillFiles are a skill's files, the script before the manifest.
func skillFiles(body string) []skills.File {
	return []skills.File{{Path: "scripts/run.sh", Content: []byte("echo " + body)}, {Path: "SKILL.md", Content: []byte(body)}}
}

// newSkill is a skill of scope and owner named name, made at minute.
func newSkill(scope skills.Scope, owner uuid.UUID, name string, minute int) (skills.Skill, []skills.File) {
	files := skillFiles(name)
	by := uuid.NewV7()
	return skills.Skill{
		ID: uuid.NewV7(), Scope: scope, OwnerID: owner,
		Name: name, Description: "Does " + name + ".", Network: skills.Offline, Resources: runs.DefaultResources,
		Digest: skills.Digest(files), Size: 42, CreatedBy: by, CreatedAt: at(minute), UpdatedBy: by, UpdatedAt: at(minute),
	}, files
}

// skillEvent is the change a skill's write tells.
func skillEvent(skill skills.Skill) assistant.Event {
	return assistant.Event{Type: assistant.SkillUpdated, ID: skill.ID, Scope: string(skill.Scope), OwnerID: skill.OwnerID}
}

// insertSkill stores a skill of scope and owner named name.
func insertSkill(t *testing.T, s Stores, scope skills.Scope, owner uuid.UUID, name string) skills.Skill {
	t.Helper()
	skill, files := newSkill(scope, owner, name, 1)
	if err := s.Skills.InsertSkill(t.Context(), skill, files, skillEvent(skill)); err != nil {
		t.Fatal(err)
	}
	return skill
}

func skillNames(list []skills.Skill) []string {
	out := make([]string, len(list))
	for i, skill := range list {
		out[i] = skill.Name
	}
	return out
}

func storedSkills(t *testing.T, s Stores) {
	ctx, channel := t.Context(), uuid.NewV7()
	in := insertSkill(t, s, skills.ScopeChannel, channel, "summarize")
	got := must(s.Skills.Skill(ctx, in.ID))(t)
	got.CreatedAt, got.UpdatedAt = got.CreatedAt.UTC(), got.UpdatedAt.UTC()
	if got.Scope != skills.ScopeChannel || got.OwnerID != channel || got.Name != "summarize" || got.Description != "Does summarize." ||
		got.Network != skills.Offline || got.Resources != runs.DefaultResources || got.Digest != in.Digest || got.Size != 42 ||
		got.ApprovedDigest != "" || got.ApprovedAt != nil || got.CreatedBy != in.CreatedBy || !got.CreatedAt.Equal(at(1)) || got.Source != nil {
		t.Errorf("stored: %+v", got)
	}
	files := must(s.Skills.Files(ctx, in.ID))(t)
	if len(files) != 2 || files[0].Path != "SKILL.md" || string(files[0].Content) != "summarize" || files[1].Path != "scripts/run.sh" {
		t.Errorf("the files by path: %+v", files)
	}
	again, againFiles := newSkill(skills.ScopeChannel, channel, "summarize", 2)
	if err := s.Skills.InsertSkill(ctx, again, againFiles, skillEvent(again)); !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("the name again in the channel: %v", err)
	}
	insertSkill(t, s, skills.ScopeChannel, uuid.NewV7(), "summarize")
	insertSkill(t, s, skills.ScopeOrganization, uuid.UUID{}, "summarize")
	if _, err := s.Skills.Skill(ctx, uuid.NewV7()); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("an unknown skill: %v", err)
	}
}

func replacedSkills(t *testing.T, s Stores) {
	ctx, ada := t.Context(), uuid.NewV7()
	in := insertSkill(t, s, skills.ScopePerson, ada, "translate")
	insertSkill(t, s, skills.ScopePerson, ada, "shorten")
	scopes := runs.SkillScopes{PersonID: ada}
	if err := s.Skills.ApproveSkill(ctx, in.ID, skills.Digest(skillFiles("other")), uuid.NewV7(), at(2), skillEvent(in)); !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("another digest approved: %v", err)
	}
	approver := uuid.NewV7()
	if err := s.Skills.ApproveSkill(ctx, in.ID, in.Digest, approver, at(2), skillEvent(in)); err != nil {
		t.Fatal(err)
	}
	if got := skillNames(must(s.Skills.ApprovedSkills(ctx, scopes))(t)); !slices.Equal(got, []string{"translate"}) {
		t.Errorf("approved: %v", got)
	}
	files := skillFiles("translate better")
	changed := in
	changed.Description, changed.Digest, changed.UpdatedAt = "Translates.", skills.Digest(files), at(3)
	if err := s.Skills.ReplaceSkill(ctx, changed, in.Digest, files, skillEvent(in)); err != nil {
		t.Fatal(err)
	}
	if err := s.Skills.ReplaceSkill(ctx, in, in.Digest, skillFiles("late"), skillEvent(in)); !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("on files that are there no more: %v", err)
	}
	got := must(s.Skills.Skill(ctx, in.ID))(t)
	if got.Description != "Translates." || got.Digest != changed.Digest || got.ApprovedDigest != in.Digest || got.ApprovedBy != approver ||
		got.ApprovedAt == nil || !got.ApprovedAt.Equal(at(2)) || !got.UpdatedAt.Equal(at(3)) {
		t.Errorf("replaced, the approval kept: %+v", got)
	}
	if got := must(s.Skills.Files(ctx, in.ID))(t); len(got) != 2 || string(got[0].Content) != "translate better" {
		t.Errorf("the new files: %+v", got)
	}
	if got := must(s.Skills.ApprovedSkills(ctx, scopes))(t); len(got) != 0 {
		t.Errorf("a changed skill is used before its approval: %v", skillNames(got))
	}
	taken := changed
	taken.Name = "shorten"
	if err := s.Skills.ReplaceSkill(ctx, taken, taken.Digest, files, skillEvent(in)); !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("renamed to a taken name: %v", err)
	}
	unknown, unknownFiles := newSkill(skills.ScopePerson, ada, "unknown", 1)
	if err := s.Skills.ReplaceSkill(ctx, unknown, unknown.Digest, unknownFiles, skillEvent(unknown)); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("an unknown skill replaced: %v", err)
	}
}

func listedSkills(t *testing.T, s Stores) {
	ctx, ada, bob, channel, bot := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	for _, sk := range []struct {
		scope skills.Scope
		owner uuid.UUID
		name  string
	}{
		{skills.ScopePerson, ada, "zeta"}, {skills.ScopePerson, ada, "alpha"}, {skills.ScopePerson, bob, "beta"},
		{skills.ScopeOrganization, uuid.UUID{}, "org"}, {skills.ScopeChannel, channel, "channel"}, {skills.ScopeAssistant, bot, "bot"},
		{skills.ScopeChannel, uuid.NewV7(), "elsewhere"},
	} {
		skill := insertSkill(t, s, sk.scope, sk.owner, sk.name)
		if err := s.Skills.ApproveSkill(ctx, skill.ID, skill.Digest, ada, at(2), skillEvent(skill)); err != nil {
			t.Fatal(err)
		}
	}
	if got := skillNames(must(s.Skills.Skills(ctx, skills.ScopePerson, nil))(t)); !slices.Equal(got, []string{"alpha", "beta", "zeta"}) {
		t.Errorf("every person's: %v", got)
	}
	if got := skillNames(must(s.Skills.Skills(ctx, skills.ScopePerson, []uuid.UUID{ada}))(t)); !slices.Equal(got, []string{"alpha", "zeta"}) {
		t.Errorf("ada's: %v", got)
	}
	if got := must(s.Skills.Skills(ctx, skills.ScopePerson, []uuid.UUID{}))(t); len(got) != 0 {
		t.Errorf("no owner's: %v", skillNames(got))
	}
	approved := skillNames(must(s.Skills.ApprovedSkills(ctx, runs.SkillScopes{AssistantID: bot, ChannelID: channel, PersonID: ada}))(t))
	if !slices.Equal(approved, []string{"alpha", "bot", "channel", "org", "zeta"}) {
		t.Errorf("what ada's run in the channel uses: %v", approved)
	}
	if got := skillNames(must(s.Skills.ApprovedSkills(ctx, runs.SkillScopes{}))(t)); !slices.Equal(got, []string{"org"}) {
		t.Errorf("what a run without scopes uses: %v", got)
	}
}

func deletedSkills(t *testing.T, s Stores) {
	ctx := t.Context()
	in := insertSkill(t, s, skills.ScopeOrganization, uuid.UUID{}, "gone")
	if err := s.Skills.DeleteSkill(ctx, in.ID, skillEvent(in)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Skills.Skill(ctx, in.ID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("deleted: %v", err)
	}
	if got := must(s.Skills.Files(ctx, in.ID))(t); len(got) != 0 {
		t.Errorf("its files: %+v", got)
	}
	if err := s.Skills.DeleteSkill(ctx, in.ID, skillEvent(in)); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("deleted again: %v", err)
	}
	insertSkill(t, s, skills.ScopeOrganization, uuid.UUID{}, "gone")
}

func sourcedSkills(t *testing.T, s Stores) {
	ctx, connector, other := t.Context(), uuid.NewV7(), uuid.NewV7()
	imported := func(connectorID uuid.UUID, name string) skills.Skill {
		skill, files := newSkill(skills.ScopeOrganization, uuid.UUID{}, name, 1)
		skill.Source = &skills.Source{ConnectorID: connectorID, URI: "skill://" + name + "/SKILL.md"}
		if err := s.Skills.InsertSkill(ctx, skill, files, skillEvent(skill)); err != nil {
			t.Fatal(err)
		}
		return skill
	}
	first, second, kept := imported(connector, "first"), imported(connector, "second"), imported(other, "kept")
	insertSkill(t, s, skills.ScopeOrganization, uuid.UUID{}, "uploaded")
	got := must(s.Skills.SkillOfSource(ctx, connector, "skill://first/SKILL.md"))(t)
	if got.ID != first.ID || got.Source == nil || *got.Source != *first.Source {
		t.Errorf("of its source: %+v", got)
	}
	if _, err := s.Skills.SkillOfSource(ctx, other, "skill://first/SKILL.md"); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("another connector's: %v", err)
	}
	var told []uuid.UUID
	if err := s.Skills.DeleteSkillsOfSource(ctx, connector, func(skill skills.Skill) assistant.Event {
		told = append(told, skill.ID)
		return skillEvent(skill)
	}); err != nil {
		t.Fatal(err)
	}
	if !sameIDs(told, []uuid.UUID{first.ID, second.ID}) {
		t.Errorf("told of: %v", told)
	}
	if got := skillNames(must(s.Skills.Skills(ctx, skills.ScopeOrganization, nil))(t)); !slices.Equal(got, []string{"kept", "uploaded"}) {
		t.Errorf("left: %v", got)
	}
	if _, err := s.Skills.Skill(ctx, kept.ID); err != nil {
		t.Errorf("the other connector's: %v", err)
	}
	if err := s.Skills.DeleteSkillsOfSource(ctx, connector, func(skills.Skill) assistant.Event {
		t.Error("told of none")
		return assistant.Event{}
	}); err != nil {
		t.Errorf("none left: %v", err)
	}
}
