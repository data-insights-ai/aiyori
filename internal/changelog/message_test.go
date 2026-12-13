// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package changelog_test

import (
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/changelog"
)

func TestParseReadsTypeScopeAndSummary(t *testing.T) {
	m, err := changelog.Parse("feat(imports): import custom emoji from Mattermost", "Why.\n\nSigned-off-by: A <a@example.org>")
	if err != nil {
		t.Fatal(err)
	}
	if m.Type != "feat" || m.Scope != "imports" || m.Summary != "import custom emoji from Mattermost" || m.Breaking {
		t.Errorf("got %+v", m)
	}
	m, err = changelog.Parse("fix: keep drafts (and their files) across devices", "")
	if err != nil || m.Scope != "" {
		t.Errorf("got %+v, %v", m, err)
	}
}

func TestParseReadsABreakingChange(t *testing.T) {
	body := "Why.\n\nBREAKING CHANGE: run init.sql before migrate,\nas OPERATIONS.md says.\nSigned-off-by: A <a@example.org>"
	m, err := changelog.Parse("feat(deploy)!: a login of its own for the work role", body)
	if err != nil {
		t.Fatal(err)
	}
	if !m.Breaking || m.BreakingNote != "run init.sql before migrate, as OPERATIONS.md says." {
		t.Errorf("got %+v", m)
	}
}

func TestParseRefuses(t *testing.T) {
	for subject, body := range map[string]string{
		"Import custom emoji":                   "",
		"feature: import custom emoji":          "",
		"Feat: import custom emoji":             "",
		"feat(Imports): import custom emoji":    "",
		"feat(): import custom emoji":           "",
		"feat:import custom emoji":              "",
		"feat: ":                                "",
		"feat: import custom emoji.":            "",
		"feat!: a login for the work role":      "no footer",
		"feat: a login for the work role":       "BREAKING CHANGE: run init.sql",
		"feat(a b): import custom emoji":        "",
		"Merge branch 'x' into main":            "",
		"fixup! feat: import custom emoji":      "",
		"feat(imports) : import custom emoji":   "",
		"feat(imports)!!: import custom emoji":  "BREAKING CHANGE: x",
		"feat(imports): import custom emoji ":   "",
		"refactor(imports/hostarchive)import x": "",
	} {
		if _, err := changelog.Parse(subject, body); err == nil {
			t.Errorf("%q / %q passes", subject, body)
		}
	}
}

func TestEveryTypeAndAScopeWithAPathPass(t *testing.T) {
	for _, typ := range changelog.Types {
		if _, err := changelog.Parse(typ+"(imports/host-archive): a summary", "Refs: 0123abc"); err != nil {
			t.Errorf("%s: %v", typ, err)
		}
	}
}

func TestCheckMessageReadsWhatTheHookGets(t *testing.T) {
	ok := []string{
		"fix(web): keep the draft\n\nWhy.\n\nSigned-off-by: A <a@example.org>\n# Please enter the commit message\n",
		"# a comment first\nfix(web): keep the draft\n",
		"fix(web): keep the draft\n# ------------------------ >8 ------------------------\nnot a message\n",
		"Merge branch 'drafts'\n",
		"fixup! fix(web): keep the draft\n",
	}
	for _, msg := range ok {
		if err := changelog.CheckMessage(msg); err != nil {
			t.Errorf("%q: %v", msg, err)
		}
	}
	bad := []string{"Keep the draft\n", "fix(web): keep the draft\nno blank line\n", "# only a comment\n"}
	for _, msg := range bad {
		if err := changelog.CheckMessage(msg); err == nil {
			t.Errorf("%q passes", msg)
		}
	}
}

func TestCheckNamesEveryBadCommit(t *testing.T) {
	err := changelog.Check([]changelog.Commit{
		{Hash: "aaaaaaaaaaaaaaaa", Text: "fix: fine"},
		{Hash: "bbbbbbbbbbbbbbbb", Text: "Not fine"},
		{Hash: "cccccccccccccccc", Text: "nope: not fine"},
	})
	if err == nil {
		t.Fatal("passes")
	}
	for _, want := range []string{"bbbbbbbbbbbb", "cccccccccccc"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%v does not name %s", err, want)
		}
	}
	for _, exempt := range []string{"aaaa"} {
		if strings.Contains(err.Error(), exempt) {
			t.Errorf("%v names %s, a good commit", err, exempt)
		}
	}
}

func TestParseReadsBothFormsOfARevert(t *testing.T) {
	m, err := changelog.Parse(`Revert "feat(chat): pin a thread"`, "This reverts commit 0123456789abcdef.\n\nSigned-off-by: A <a@example.org>")
	if err != nil || m.Type != "revert" || m.Reverts != "0123456789abcdef" || m.Summary != "Reverted: pin a thread" || m.Scope != "chat" {
		t.Errorf("git revert: %+v, %v", m, err)
	}
	m, err = changelog.Parse("revert(chat): pin a thread again later", "It broke the sidebar.\n\nRefs: 0123abc")
	if err != nil || m.Reverts != "0123abc" {
		t.Errorf("revert: %+v, %v", m, err)
	}
	// revert.reference: the author writes the subject, Git the reference.
	m, err = changelog.Parse("revert(chat): pin a thread again later", "This reverts commit 0123abc (feat(chat): pin a thread, 2026-12-01).")
	if err != nil || m.Reverts != "0123abc" {
		t.Errorf("revert.reference: %+v, %v", m, err)
	}
	m, err = changelog.Parse(`Revert "Pin a thread"`, "This reverts commit 0123abc (Pin a thread, 2026-11-01).")
	if err != nil || m.Reverts != "0123abc" || m.Summary != `Reverted: Pin a thread` {
		t.Errorf("git revert of an old-style commit: %+v, %v", m, err)
	}
	for subject, body := range map[string]string{
		`Revert "feat(chat): pin a thread"`: "Pins broke the sidebar.",
		"revert: pin a thread":              "Refs: not-a-hash",
	} {
		if _, err := changelog.Parse(subject, body); err == nil {
			t.Errorf("%q / %q passes without the reverted commit", subject, body)
		}
	}
}

// The range check and the hook hold a message to the same rules: a body
// starts after a blank line.
func TestCheckWantsABlankLineAfterTheSubject(t *testing.T) {
	err := changelog.Check([]changelog.Commit{{Hash: "eeeeeeeeeeee", Text: "fix(web): keep the draft\nno blank line"}})
	if err == nil || !strings.Contains(err.Error(), "blank line") {
		t.Errorf("check: %v", err)
	}
	if err := changelog.CheckMessage("fix(web): keep the draft\nno blank line\n"); err == nil {
		t.Error("the hook lets it pass")
	}
}
