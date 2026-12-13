// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills/proposals"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// Every query of the proposals against the real schema: the work role
// stores one with its notification, the api lists, reads, ends and
// erases them, and a skill's deletion takes its proposals along.
func TestSkillProposalsAgainstPostgreSQL(t *testing.T) {
	pool, name := testdb.New(t)
	events := outbox.NewWriter(outbox.Table(pool), nil)
	skillStore := postgres.NewSkills(pool, postgres.WithOutbox(events))
	api := postgres.NewSkillProposals(pool, postgres.WithOutbox(events))
	work := postgres.NewSkillProposals(testdb.Pool(t, name, "aiyori_work"), postgres.WithOutbox(events))
	ctx := t.Context()
	files := []skills.File{{Path: "SKILL.md", Content: []byte("---\nname: release-notes\n---\n")}}
	person := uuid.NewV7()
	skill := storedSkill(skills.ScopePerson, person, files)
	if err := skillStore.InsertSkill(ctx, skill, files, changed); err != nil {
		t.Fatal(err)
	}
	p := proposals.Proposal{
		ID: uuid.NewV7(), SkillID: skill.ID, Scope: skills.ScopePerson, OwnerID: person, Name: "release-notes", BaseDigest: skill.Digest,
		Digest: skills.Digest(files), Size: 1, Reason: "The notes missed the version.", AssistantID: uuid.NewV7(), RequestedBy: person,
		RunID: uuid.NewV7(), Recipients: []uuid.UUID{person}, CreatedAt: time.Now().UTC().Truncate(time.Microsecond),
	}
	told := []notify.Message{notify.Request{
		ID: proposals.RequestID(p.ID, person), Recipients: []notify.Recipient{{UserID: person, Source: proposals.SourceSkillProposal}},
	}}
	ev := assistant.Event{Type: assistant.SkillProposalUpdated, ID: p.ID, Topics: []string{"user:" + person.String()}}
	if err := work.InsertProposal(ctx, p, files, told, ev); err != nil {
		t.Fatal(err)
	}
	newOne := p
	newOne.ID, newOne.SkillID, newOne.BaseDigest, newOne.Scope, newOne.OwnerID = uuid.NewV7(), uuid.Nil(), "", skills.ScopeOrganization, uuid.Nil()
	if err := work.InsertProposal(ctx, newOne, files, nil, ev); err != nil {
		t.Fatal(err)
	}
	if n, err := work.Pending(ctx, skill.ID, "", uuid.Nil()); err != nil || n != 1 {
		t.Errorf("pending for the skill: %d, %v", n, err)
	}
	if n, err := work.Pending(ctx, uuid.Nil(), skills.ScopeOrganization, uuid.Nil()); err != nil || n != 1 {
		t.Errorf("pending new: %d, %v", n, err)
	}
	checkProposalsRead(t, api, p, newOne, skill)
	if err := api.DeleteProposal(ctx, newOne.ID, ev); err != nil {
		t.Fatal(err)
	}
	if err := api.DeleteProposal(ctx, newOne.ID, ev); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("twice: %v", err)
	}
	if err := skillStore.DeleteSkill(ctx, skill.ID, changed); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Proposal(ctx, p.ID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("a deleted skill's proposal stays: %v", err)
	}
	if err := api.DeleteProposalsOf(ctx, person); err != nil {
		t.Fatal(err)
	}
}

// checkProposalsRead reads p and newOne back as the api does.
func checkProposalsRead(t *testing.T, api *postgres.SkillProposals, p, newOne proposals.Proposal, skill skills.Skill) {
	t.Helper()
	ctx := t.Context()
	got, err := api.Proposal(ctx, p.ID)
	if err != nil || got.SkillID != skill.ID || got.BaseDigest != skill.Digest || got.Recipients[0] != p.RequestedBy || !got.CreatedAt.Equal(p.CreatedAt) {
		t.Errorf("proposal %+v, %v", got, err)
	}
	if fs, err := api.Files(ctx, p.ID); err != nil || len(fs) != 1 || fs[0].Path != "SKILL.md" {
		t.Errorf("files %+v, %v", fs, err)
	}
	if all, err := api.ProposalsFor(ctx, p.RequestedBy, false, 10); err != nil || len(all) != 2 || all[0].ID != newOne.ID {
		t.Errorf("the recipient's %+v, %v", all, err)
	}
	other := uuid.NewV7()
	if none, err := api.ProposalsFor(ctx, other, false, 10); err != nil || len(none) != 0 {
		t.Errorf("another's %+v, %v", none, err)
	}
	// An admin decides all but a person's skill's, told or not.
	if admin, err := api.ProposalsFor(ctx, other, true, 10); err != nil || len(admin) != 1 || admin[0].ID != newOne.ID {
		t.Errorf("an admin's %+v, %v", admin, err)
	}
	if mine, err := api.ProposalsOf(ctx, p.RequestedBy); err != nil || len(mine) != 2 {
		t.Errorf("the person's %+v, %v", mine, err)
	}
}
