// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package changelog_test

import (
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/changelog"
)

const existing = `# Changelog

What each release added and fixed.

## [Unreleased]

Written by hand.

## [0.1.0] - 2026-12-01

The first release.
`

func TestSectionGroupsTheCommitsAUserNotices(t *testing.T) {
	section, err := changelog.Section(changelog.Release{
		Version: "v0.2.0", Date: "2027-01-15", Notes: "\nWritten by hand.\n",
		Commits: []changelog.Commit{
			{Hash: "1111111111", Text: "fix(web): keep the draft"},
			{Hash: "2222222222", Text: "feat: translate a thread"},
			{Hash: "3333333333", Text: "feat(chat): pin a thread"},
			{Hash: "4444444444", Text: "refactor(chat)!: one store per part\n\nBREAKING CHANGE: run migrate first."},
			{Hash: "5555555555", Text: "chore: update the tools"},
			{Hash: "6666666666", Text: "perf(search): answer from the index"},
			{Hash: "7777777777", Text: "docs: explain the inbox"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	link := "https://github.com/data-insights-ai/aiyori/commit/"
	want := `## [0.2.0] - 2027-01-15

Written by hand.

### Breaking

- **chat:** one store per part ([4444444](` + link + `4444444444))

  run migrate first.

### Added

- **chat:** pin a thread ([3333333](` + link + `3333333333))
- translate a thread ([2222222](` + link + `2222222222))

### Changed

- **search:** answer from the index ([6666666](` + link + `6666666666))

### Fixed

- **web:** keep the draft ([1111111](` + link + `1111111111))
`
	if section != want {
		t.Errorf("section:\n%s\nwant:\n%s", section, want)
	}
}

func TestSectionRefusesABadVersionAndLeavesOutOtherCommits(t *testing.T) {
	if _, err := changelog.Section(changelog.Release{Version: "0.2.0"}); err == nil {
		t.Error("a version without v passes")
	}
	section, err := changelog.Section(changelog.Release{Version: "v0.2.0", Date: "2027-01-15", Commits: []changelog.Commit{{Text: "Pin a thread"}}})
	if err != nil || section != "## [0.2.0] - 2027-01-15\n" {
		t.Errorf("a commit that is not conventional: %q, %v; want it left out", section, err)
	}
}

func TestInsertEmptiesUnreleasedAndAddsTheSection(t *testing.T) {
	notes, err := changelog.UnreleasedNotes(existing)
	if err != nil || notes != "Written by hand." {
		t.Fatalf("notes %q, %v", notes, err)
	}
	got, err := changelog.Insert(existing, "## [0.2.0] - 2027-01-15\n\nWritten by hand.\n")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(existing, "## [Unreleased]\n\nWritten by hand.\n", "## [Unreleased]\n\n## [0.2.0] - 2027-01-15\n\nWritten by hand.\n", 1)
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if again, err := changelog.UnreleasedNotes(got); err != nil || again != "" {
		t.Errorf("Unreleased keeps %q, %v", again, err)
	}
	if _, err := changelog.Insert(got, "## [0.2.0] - 2027-01-16\n"); err == nil {
		t.Error("a second section of the same version passes")
	}
	if _, err := changelog.Insert("# Changelog\n", "## [0.2.0] - 2027-01-15\n"); err == nil {
		t.Error("a changelog without Unreleased passes")
	}
}

func TestNotesAreTheReleasesSection(t *testing.T) {
	notes, err := changelog.Notes(existing, "v0.1.0")
	if err != nil || notes != "The first release.\n" {
		t.Errorf("notes %q, %v", notes, err)
	}
	if _, err := changelog.Notes(existing, "v0.3.0"); err == nil {
		t.Error("a release without a section passes")
	}
	if _, err := changelog.Notes("## [0.1.0] - 2026-12-01\n\n## [0.0.1] - 2026-11-01\n", "v0.1.0"); err == nil {
		t.Error("an empty section passes")
	}
}

// A commit and its revert in the same range cancel out; a revert of the
// revert keeps the original.
func TestSectionLeavesOutWhatWasReverted(t *testing.T) {
	section, err := changelog.Section(changelog.Release{
		Version: "v0.2.0", Date: "2027-01-15",
		Commits: []changelog.Commit{
			{Hash: "aaaaaaaaaaaa", Text: "feat(chat): pin a thread"},
			{Hash: "bbbbbbbbbbbb", Text: "Revert \"feat(chat): pin a thread\"\n\nThis reverts commit aaaaaaaaaaaa."},
			{Hash: "cccccccccccc", Text: "fix(web): keep the draft"},
			{Hash: "dddddddddddd", Text: "revert(web): keep the draft\n\nIt lost drafts.\n\nRefs: ccccccc"},
			{Hash: "eeeeeeeeeeee", Text: "Revert \"revert(web): keep the draft\"\n\nThis reverts commit dddddddddddd."},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(section, "pin a thread") || strings.Contains(section, "Removed") || !strings.Contains(section, "### Fixed\n\n- **web:** keep the draft") {
		t.Errorf("section:\n%s", section)
	}
}

// A revert of a commit an earlier release shipped is listed under Removed.
func TestSectionListsARevertOfAnEarlierRelease(t *testing.T) {
	section, err := changelog.Section(changelog.Release{
		Version: "v0.3.0", Date: "2027-02-01",
		Commits: []changelog.Commit{
			{Hash: "aaaaaaaaaaaa", Text: "Revert \"feat(chat): pin a thread\"\n\nThis reverts commit 0123456789ab."},
			{Hash: "bbbbbbbbbbbb", Text: "revert: translation of whole threads\n\nIt cost too much.\n\nRefs: 0123abc"},
			{Hash: "cccccccccccc", Text: "fix(web): keep the draft"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	link := "https://github.com/data-insights-ai/aiyori/commit/"
	want := "### Removed\n\n- **chat:** Reverted: pin a thread ([aaaaaaa](" + link + "aaaaaaaaaaaa))\n" +
		"- translation of whole threads ([bbbbbbb](" + link + "bbbbbbbbbbbb))\n\n### Fixed\n"
	if !strings.Contains(section, want) {
		t.Errorf("section:\n%s\nwant it to hold:\n%s", section, want)
	}
}

// The first release has no earlier tag to list the commits since: its
// section is the hand-written text alone.
func TestTheFirstReleaseIsItsNotesAlone(t *testing.T) {
	section, err := changelog.Section(changelog.Release{
		Version: "v0.1.0", Date: "2026-12-01", Notes: "The initial release.", First: true,
		Commits: []changelog.Commit{{Hash: "aaaaaaaaaaaa", Text: "feat(chat): pin a thread"}},
	})
	if err != nil || section != "## [0.1.0] - 2026-12-01\n\nThe initial release.\n" {
		t.Errorf("section %q, %v", section, err)
	}
}

// A commit text that names a placeholder in angle brackets stays text, so
// the documentation site that includes the changelog still builds.
func TestAngleBracketsInACommitStayText(t *testing.T) {
	got, err := changelog.Section(changelog.Release{Version: "v1.0.0", Date: "2026-01-01", Commits: []changelog.Commit{{
		Hash: "0123456789abcdef", Text: "feat(identity)!: scopes per area\n\nBREAKING CHANGE: use <tag>:admin-read\n",
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "<tag>") || !strings.Contains(got, "&lt;tag&gt;:admin-read") {
		t.Errorf("section:\n%s", got)
	}
}
