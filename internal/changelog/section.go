// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package changelog

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// commitURL links an entry to its commit.
const commitURL = "https://github.com/data-insights-ai/aiyori/commit/"

const unreleasedHeading = "## [Unreleased]"

// groups are the changelog's headings in Keep a Changelog's order and the
// types each takes. Breaking changes of any type come first and only
// there; refactor, docs, test, build, ci and chore change nothing a user
// or admin notices and stay out. A revert whose commit shipped in an
// earlier release is listed under Removed; one whose commit is in the same
// release drops out with it (withoutReverted).
var groups = []struct {
	heading string
	types   []string
}{
	{"Added", []string{"feat"}},
	{"Changed", []string{"perf"}},
	{"Removed", []string{"revert"}},
	{"Fixed", []string{"fix"}},
}

// Release is what a release's section is written from.
type Release struct {
	// Version is the tag, vX.Y.Z.
	Version string
	// Date is the release day, YYYY-MM-DD.
	Date string
	// Notes is the text written under Unreleased by hand; it opens the
	// section.
	Notes string
	// First is set for the first release: there is no earlier tag to list
	// the commits since, so its section is the notes alone.
	First   bool
	Commits []Commit
	// API is the contract's changes since the last release (oasdiff).
	API []APIChange
}

// Section renders a release's section: its heading, the hand-written
// notes, then, after the first release, the commits by group, each group
// by scope, and the API changes.
func Section(r Release) (string, error) {
	if !releaseTag.MatchString(r.Version) && !PreRelease(r.Version) {
		return "", fmt.Errorf("version %q is not vX.Y.Z, vX.Y.Z-beta.N or vX.Y.Z-rc.N", r.Version)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "## [%s] - %s\n", strings.TrimPrefix(r.Version, "v"), r.Date)
	if notes := strings.TrimSpace(r.Notes); notes != "" {
		fmt.Fprintf(&b, "\n%s\n", notes)
	}
	if r.First {
		return b.String(), nil
	}
	entries := parsed(r.Commits)
	writeGroup(&b, "Breaking", entries, func(e entry) bool { return e.Breaking })
	for _, g := range groups {
		writeGroup(&b, g.heading, entries, func(e entry) bool { return !e.Breaking && slices.Contains(g.types, e.Type) })
	}
	writeAPI(&b, r.API)
	return b.String(), nil
}

type entry struct {
	Message
	hash string
}

// parsed reads the Conventional Commits, sorted by scope (unscoped last)
// and keeping their order within a scope. A commit that is not
// conventional is left out. A commit and
// its revert in the same range cancel out; neither is listed.
func parsed(commits []Commit) []entry {
	entries := make([]entry, 0, len(commits))
	for _, c := range commits {
		m, err := ParseText(c.Text)
		if err != nil {
			continue
		}
		entries = append(entries, entry{Message: m, hash: c.Hash})
	}
	entries = withoutReverted(entries)
	slices.SortStableFunc(entries, func(a, b entry) int {
		switch {
		case a.Scope == "" && b.Scope != "":
			return 1
		case a.Scope != "" && b.Scope == "":
			return -1
		}
		return cmp.Compare(a.Scope, b.Scope)
	})
	return entries
}

func writeGroup(b *strings.Builder, heading string, entries []entry, in func(entry) bool) {
	first := true
	for _, e := range entries {
		if !in(e) {
			continue
		}
		if first {
			fmt.Fprintf(b, "\n### %s\n\n", heading)
			first = false
		}
		b.WriteString("- ")
		if e.Scope != "" {
			fmt.Fprintf(b, "**%s:** ", e.Scope)
		}
		fmt.Fprintf(b, "%s ([%.7s](%s%s))\n", prose(e.Summary), e.hash, commitURL, e.hash)
		if e.Breaking && e.BreakingNote != "" {
			fmt.Fprintf(b, "\n  %s\n", prose(e.BreakingNote))
		}
	}
}

// UnreleasedNotes returns the text under the Unreleased heading.
func UnreleasedNotes(changelog string) (string, error) {
	start, end, err := sectionBounds(changelog, unreleasedHeading)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(changelog[start:end]), nil
}

// Insert replaces the Unreleased section's text by an empty Unreleased
// heading and the release's section below it.
func Insert(changelog, section string) (string, error) {
	start, end, err := sectionBounds(changelog, unreleasedHeading)
	if err != nil {
		return "", err
	}
	version, _, _ := strings.Cut(section, "] - ")
	if strings.Contains(changelog, "\n"+version+"] - ") {
		return "", fmt.Errorf("CHANGELOG.md already has a section %s]", version)
	}
	return changelog[:start] + "\n" + strings.TrimRight(section, "\n") + "\n\n" + strings.TrimLeft(changelog[end:], "\n"), nil
}

// Notes returns a release's section without its heading: the GitHub
// release's text.
func Notes(changelog, version string) (string, error) {
	start, end, err := sectionBounds(changelog, fmt.Sprintf("## [%s] - ", strings.TrimPrefix(version, "v")))
	if err != nil {
		return "", err
	}
	notes := strings.TrimSpace(changelog[start:end])
	if notes == "" {
		return "", fmt.Errorf("the section of %s is empty", version)
	}
	return notes + "\n", nil
}

// sectionBounds finds the line that starts with prefix and returns where
// the text after that line starts and where the next "## " heading starts.
func sectionBounds(changelog, prefix string) (int, int, error) {
	at := -1
	if strings.HasPrefix(changelog, prefix) {
		at = 0
	} else if i := strings.Index(changelog, "\n"+prefix); i >= 0 {
		at = i + 1
	}
	if at < 0 {
		return 0, 0, errors.New("CHANGELOG.md has no heading " + strings.TrimSpace(prefix))
	}
	start := len(changelog)
	if nl := strings.IndexByte(changelog[at:], '\n'); nl >= 0 {
		start = at + nl + 1
	}
	end := len(changelog)
	if strings.HasPrefix(changelog[start:], "## ") {
		end = start
	} else if next := strings.Index(changelog[start:], "\n## "); next >= 0 {
		end = start + next + 1
	}
	return start, end, nil
}

// withoutReverted drops each revert together with the commit it undoes
// when both are in entries. The newest revert pairs first, so a revert of
// a revert cancels that revert and keeps the original commit.
func withoutReverted(entries []entry) []entry {
	dropped := make([]bool, len(entries))
	for i := len(entries) - 1; i >= 0; i-- {
		if dropped[i] || entries[i].Reverts == "" {
			continue
		}
		for j := i - 1; j >= 0; j-- {
			if !dropped[j] && strings.HasPrefix(entries[j].hash, entries[i].Reverts) {
				dropped[i], dropped[j] = true, true
				break
			}
		}
	}
	kept := entries[:0]
	for i, e := range entries {
		if !dropped[i] {
			kept = append(kept, e)
		}
	}
	return kept
}

// commitText escapes what Markdown renderers read as HTML: the changelog
// is included in the documentation site, where a `<tag>` in a commit
// message would open an element the page never closes.
var commitText = strings.NewReplacer("<", "&lt;", ">", "&gt;")

// prose is a commit's text as changelog Markdown.
func prose(s string) string { return commitText.Replace(s) }
