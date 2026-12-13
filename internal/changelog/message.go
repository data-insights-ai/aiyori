// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package changelog reads commit messages as Conventional Commits 1.0
// (CONTRIBUTING.md), checks them for `make lint-commits` and the
// commit-msg hook, and writes a release's section of CHANGELOG.md from
// them (`make changelog`). One parser serves all three.
package changelog

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Types are the commit types a subject may start with.
var Types = []string{"feat", "fix", "perf", "refactor", "docs", "test", "build", "ci", "chore", "revert"}

var header = regexp.MustCompile(`^([a-z]+)(\(([^()]*)\))?(!)?: (.*)$`)

var scopePattern = regexp.MustCompile(`^[a-z0-9]+(?:[-/][a-z0-9]+)*$`)

// breakingFooter starts the footer that describes a breaking change; the
// spec allows both spellings.
var breakingFooter = regexp.MustCompile(`^BREAKING[ -]CHANGE: *(.*)$`)

// Message is a parsed commit message.
type Message struct {
	Type     string
	Scope    string
	Summary  string
	Breaking bool
	// BreakingNote is the text of the BREAKING CHANGE footer.
	BreakingNote string
	// Reverts is the (possibly abbreviated) hash a revert undoes.
	Reverts string
}

// Parse reads a commit's subject and body. A breaking change carries both
// the `!` and the footer: the `!` shows it in the history, the footer says
// what an operator or a client must do. A revert names the commit it
// undoes: Git's `Revert "…"` with its "This reverts commit <hash>." line,
// or `revert:` with a `Refs: <hash>` footer or that line (with
// revert.reference, Git leaves the subject to the author).
func Parse(subject, body string) (Message, error) {
	if msg, ok := parseRevert(subject, body); ok {
		return msg, nil
	}
	m := header.FindStringSubmatch(subject)
	if m == nil {
		return Message{}, errors.New(`subject is not "type(scope): summary"`)
	}
	msg := Message{Type: m[1], Scope: m[3], Breaking: m[4] == "!", Summary: m[5]}
	if !slices.Contains(Types, msg.Type) {
		return Message{}, fmt.Errorf("type %q is none of %s", msg.Type, strings.Join(Types, ", "))
	}
	if m[2] != "" && !scopePattern.MatchString(msg.Scope) {
		return Message{}, fmt.Errorf("scope %q is not lowercase words joined by - or /", msg.Scope)
	}
	if err := checkSummary(msg.Summary); err != nil {
		return Message{}, err
	}
	note, found := breakingNote(body)
	switch {
	case msg.Breaking && !found:
		return Message{}, errors.New(`"!" needs a "BREAKING CHANGE: …" footer that says what to do`)
	case !msg.Breaking && found:
		return Message{}, errors.New(`a "BREAKING CHANGE:" footer needs "!" before the colon of the subject`)
	}
	msg.BreakingNote = note
	if msg.Type == "revert" {
		ref := refsFooter.FindStringSubmatch(body)
		if ref == nil {
			ref = revertedBy.FindStringSubmatch(body)
		}
		if ref == nil {
			return Message{}, errors.New(`"revert:" needs a "Refs: <hash>" footer or Git's "This reverts commit <hash>" line`)
		}
		msg.Reverts = ref[1]
	}
	return msg, nil
}

func checkSummary(s string) error {
	switch {
	case strings.TrimSpace(s) == "":
		return errors.New("summary is empty")
	case strings.TrimSpace(s) != s:
		return errors.New("summary starts or ends with a space")
	case strings.HasSuffix(s, "."):
		return errors.New("summary ends with a period")
	}
	return nil
}

// breakingNote returns the BREAKING CHANGE footer's text up to the next
// blank line or trailer.
func breakingNote(body string) (string, bool) {
	lines := strings.Split(body, "\n")
	for i, line := range lines {
		m := breakingFooter.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		note := []string{strings.TrimSpace(m[1])}
		for _, next := range lines[i+1:] {
			if strings.TrimSpace(next) == "" || trailer.MatchString(next) {
				break
			}
			note = append(note, strings.TrimSpace(next))
		}
		return strings.TrimSpace(strings.Join(note, " ")), true
	}
	return "", false
}

var trailer = regexp.MustCompile(`^[A-Za-z][A-Za-z-]*: `)

// gitRevert is the subject `git revert` writes, and revertedBy the line it
// puts in the body, with the subject and date in parentheses when
// revert.reference is set; refsFooter names the reverted commit of a `revert:`.
var (
	gitRevert  = regexp.MustCompile(`^Revert "(.+)"$`)
	revertedBy = regexp.MustCompile(`(?m)^This reverts commit ([0-9a-f]{7,40})(?: \(.*\))?\.$`)
	refsFooter = regexp.MustCompile(`(?m)^Refs: ([0-9a-f]{7,40})\b`)
)

// parseRevert reads Git's own revert message, which is not of the form
// "type: summary", as a revert of the commit its body names.
func parseRevert(subject, body string) (Message, bool) {
	m := gitRevert.FindStringSubmatch(subject)
	if m == nil {
		return Message{}, false
	}
	hash := revertedBy.FindStringSubmatch(body)
	if hash == nil {
		return Message{}, false
	}
	// The changelog lists it as "Reverted: " and what the original said.
	msg := Message{Type: "revert", Summary: "Reverted: " + m[1], Reverts: hash[1]}
	if original, err := Parse(m[1], ""); err == nil {
		msg.Scope, msg.Summary = original.Scope, "Reverted: "+original.Summary
	}
	return msg, true
}

// ParseText reads a whole commit message: the subject, a blank line, the
// body with its footers.
func ParseText(text string) (Message, error) {
	subject, body, _ := strings.Cut(strings.Trim(text, "\n"), "\n")
	if body != "" && !strings.HasPrefix(body, "\n") {
		return Message{}, errors.New("a blank line must separate the subject from the body")
	}
	return Parse(subject, strings.TrimLeft(body, "\n"))
}

// CheckMessage checks a message as the commit-msg hook gets it: Git's
// comment lines and everything below the scissors line are not part of
// it. Merge commits keep Git's message, and fixup!, squash! and amend!
// commits are squashed before they merge (the range check catches any
// left), so the hook lets them pass.
func CheckMessage(raw string) error {
	var kept []string
	for line := range strings.SplitSeq(raw, "\n") {
		if strings.HasPrefix(line, "# ------------------------ >8 ------------------------") {
			break
		}
		if !strings.HasPrefix(line, "#") {
			kept = append(kept, line)
		}
	}
	text := strings.Trim(strings.Join(kept, "\n"), "\n")
	for _, prefix := range []string{"Merge ", "fixup! ", "squash! ", "amend! "} {
		if strings.HasPrefix(text, prefix) {
			return nil
		}
	}
	_, err := ParseText(text)
	return err
}
