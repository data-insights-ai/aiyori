// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"errors"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

func storedSkill(scope skills.Scope, owner uuid.UUID, files []skills.File) skills.Skill {
	at := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	by := uuid.NewV7()
	return skills.Skill{
		ID: uuid.NewV7(), Scope: scope, OwnerID: owner,
		Name: "release-notes", Description: "Writes release notes.", Network: skills.Offline,
		Resources: runs.Resources{CPUMillis: 250, MemoryMiB: 128, Timeout: 90 * time.Second},
		Digest:    skills.Digest(files), Size: 1, CreatedBy: by, CreatedAt: at, UpdatedBy: by, UpdatedAt: at,
	}
}

// changed is a skill.updated event for one person.
var changed = assistant.Event{Type: assistant.SkillUpdated, ID: uuid.NewV7(), Scope: "person", Topics: []string{"user:" + uuid.NewV7().String()}}

// Every query against the real schema: the api's login stores, replaces,
// approves and deletes, each with its event in the outbox; the work
// role's reads what runs use.
func TestSkillsAgainstPostgreSQL(t *testing.T) {
	pool, name := testdb.New(t)
	wakes := 0
	store := postgres.NewSkills(pool, postgres.WithOutbox(outbox.NewWriter(outbox.Table(pool), func() { wakes++ })))
	ctx := t.Context()
	files := []skills.File{{Path: "SKILL.md", Content: []byte("---\nname: release-notes\n---\n")}, {Path: "references/a.md", Content: []byte{0xff}}}
	channel := uuid.NewV7()
	s := storedSkill(skills.ScopeChannel, channel, files)
	if err := store.InsertSkill(ctx, s, files, changed); err != nil {
		t.Fatal(err)
	}
	if err := store.InsertSkill(ctx, storedSkill(skills.ScopeChannel, channel, files), files, changed); !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("a name twice in a scope: %v", err)
	}
	if wakes != 1 {
		t.Errorf("%d wakes: a refused write sends nothing", wakes)
	}
	org := storedSkill(skills.ScopeOrganization, uuid.Nil(), files)
	if err := store.InsertSkill(ctx, org, files, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	if err := store.ApproveSkill(ctx, s.ID, "sha256:"+strings.Repeat("0", 64), uuid.NewV7(), time.Now(), changed); !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("another digest: %v", err)
	}
	if err := store.ApproveSkill(ctx, s.ID, s.Digest, uuid.NewV7(), time.Now(), changed); err != nil {
		t.Fatal(err)
	}
	work := postgres.NewSkills(testdb.Pool(t, name, "aiyori_work"))
	approved, err := work.ApprovedSkills(ctx, runs.SkillScopes{ChannelID: channel})
	if err != nil || len(approved) != 1 || approved[0].ID != s.ID || !approved[0].Approved() {
		t.Fatalf("approved %+v, %v", approved, err)
	}
	if other, err := work.ApprovedSkills(ctx, runs.SkillScopes{ChannelID: uuid.NewV7()}); err != nil || len(other) != 0 {
		t.Errorf("another channel: %+v, %v", other, err)
	}
	read, err := work.Files(ctx, s.ID)
	if err != nil || skills.Digest(read) != s.Digest {
		t.Errorf("files %+v, %v", read, err)
	}
	replaceListDelete(t, store, s, channel)
	if wakes != 4 {
		t.Errorf("%d wakes: one per change", wakes)
	}
}

// replaceListDelete changes the approved skill s of channel, lists the
// scopes and deletes it with its files.
func replaceListDelete(t *testing.T, store *postgres.Skills, s skills.Skill, channel uuid.UUID) {
	t.Helper()
	ctx := t.Context()
	files := []skills.File{{Path: "SKILL.md", Content: []byte("changed")}}
	was := s.Digest
	s.Digest = skills.Digest(files)
	if err := store.ReplaceSkill(ctx, s, was, files, changed); err != nil {
		t.Fatal(err)
	}
	got, err := store.Skill(ctx, s.ID)
	if err != nil || got.Approved() || got.ApprovedDigest == "" || got.Digest != s.Digest || got.Resources != s.Resources {
		t.Errorf("replaced %+v, %v", got, err)
	}
	if list, err := store.Skills(ctx, skills.ScopeChannel, []uuid.UUID{channel}); err != nil || len(list) != 1 {
		t.Errorf("of the channel: %+v, %v", list, err)
	}
	if list, err := store.Skills(ctx, skills.ScopeOrganization, nil); err != nil || len(list) != 1 || list[0].OwnerID != uuid.Nil() {
		t.Errorf("of the organization: %+v, %v", list, err)
	}
	if err := store.DeleteSkill(ctx, s.ID, changed); err != nil {
		t.Fatal(err)
	}
	if left, err := store.Files(ctx, s.ID); err != nil || len(left) != 0 {
		t.Errorf("files after delete: %+v, %v", left, err)
	}
	if _, err := store.Skill(ctx, s.ID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("deleted: %v", err)
	}
}
