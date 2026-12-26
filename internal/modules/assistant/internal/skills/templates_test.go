// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package skills_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
)

func filesOf(list []skills.File) map[string][]byte {
	out := map[string][]byte{}
	for _, f := range list {
		out[f.Path] = f.Content
	}
	return out
}

// A template's skill part is created as its applier could by hand, with
// the digest Inspect showed, and approved only where they could approve
// it themselves: scripts only by an admin.
func TestATemplatesSkillIsCreatedAndApprovedAsByHand(t *testing.T) {
	f := newFixture()
	parts := skills.ForTemplates{Service: f.service}
	plain := filesOf(folder("release-notes"))
	digest, approves, err := parts.Inspect(f.owner, plain)
	if err != nil || !approves {
		t.Fatalf("inspect %v %v", approves, err)
	}
	if err := parts.MayCreate(f.member, f.assistID); !errors.Is(err, assistant.ErrForbidden) {
		t.Errorf("one who does not manage the assistant: %v", err)
	}
	if err := parts.MayCreate(f.owner, f.assistID); err != nil {
		t.Fatal(err)
	}
	id, created, err := parts.Create(f.owner, f.assistID, plain)
	if err != nil || created != digest {
		t.Fatalf("create %v %q, want %q", err, created, digest)
	}
	if err := parts.Approve(f.owner, id, digest); err != nil {
		t.Errorf("approve: %v", err)
	}
	scripts := filesOf(folder("release-notes", skills.File{Path: "scripts/run.sh", Content: []byte("echo")}))
	if _, approves, err := parts.Inspect(f.owner, scripts); err != nil || approves {
		t.Errorf("scripts by their manager: %v %v", approves, err)
	}
	if _, approves, err := parts.Inspect(f.admin, scripts); err != nil || !approves {
		t.Errorf("scripts by an admin: %v %v", approves, err)
	}
	if err := parts.Delete(f.owner, id); err != nil {
		t.Errorf("delete: %v", err)
	}
}

// An update reads what a skill's current version has and replaces it,
// which waits for an approval as a skill changed by hand does.
func TestATemplatesSkillIsReplaced(t *testing.T) {
	f := newFixture()
	parts := skills.ForTemplates{Service: f.service}
	first := filesOf(folder("release-notes"))
	id, digest, err := parts.Create(f.owner, f.assistID, first)
	if err != nil {
		t.Fatal(err)
	}
	if err := parts.Approve(f.owner, id, digest); err != nil {
		t.Fatal(err)
	}
	now, err := parts.Contents(f.owner, id)
	if err != nil || !now.Approved || now.Digest != digest || len(now.Files) != len(first) ||
		!bytes.Equal(now.Files["SKILL.md"], first["release-notes/SKILL.md"]) {
		t.Errorf("read %v %v", now, err)
	}
	next := filesOf(folder("release-notes", skills.File{Path: "more.md", Content: []byte("More.")}))
	want, _, err := parts.Inspect(f.owner, next)
	if err != nil {
		t.Fatal(err)
	}
	replaced, err := parts.Replace(f.owner, id, digest, next)
	if err != nil || replaced != want || replaced == digest {
		t.Errorf("replaced %q, want %q: %v", replaced, want, err)
	}
	if _, err := parts.Replace(f.owner, id, digest, first); !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("on files that are there no more: %v", err)
	}
	now, err = parts.Contents(f.owner, id)
	if err != nil || now.Approved || string(now.Files["more.md"]) != "More." {
		t.Errorf("read again %v %v", now, err)
	}
}
