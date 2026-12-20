// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package changelog

import (
	"cmp"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Levels of oasdiff's changelog; LevelBreaking is its ERR.
const (
	LevelInfo     = 1
	LevelWarning  = 2
	LevelBreaking = 3
)

// APIChange is one change of the REST contract since the last release, as
// `oasdiff changelog --format json` reports it (make api-breaking).
type APIChange struct {
	ID        string `json:"id"`
	Text      string `json:"text"`
	Level     int    `json:"level"`
	Operation string `json:"operation"`
	Path      string `json:"path"`
}

// ParseAPIChanges reads oasdiff's JSON changelog.
func ParseAPIChanges(raw []byte) ([]APIChange, error) {
	var changes []APIChange
	if err := json.Unmarshal(raw, &changes); err != nil {
		return nil, fmt.Errorf("oasdiff changelog: %w", err)
	}
	return changes, nil
}

// apiRule names the rule every refusal below points to.
const apiRule = "docs/adr/0033-api-compatibility-and-versions.md"

// CheckAPI fails when the contract breaks a client of the last release
// but no commit since it that changes the contract (api/) says so with
// `!` and `BREAKING CHANGE:`: a marker on an unrelated commit (a deploy
// break) does not cover a break of the REST API.
func CheckAPI(changes []APIChange, commits []Commit) error {
	breaking := breakingChanges(changes)
	if len(breaking) == 0 {
		return nil
	}
	for _, c := range markedBreaking(commits) {
		if slices.ContainsFunc(c.Files, func(f string) bool { return strings.HasPrefix(f, "api/") }) {
			return nil
		}
	}
	return fmt.Errorf("the API breaks clients of the last release, and no commit since it that changes api/ is marked breaking:\n%s\n"+
		"keep the old form beside the new one, or mark the commit that breaks it with \"!\" and a \"BREAKING CHANGE:\" footer;"+
		" it then ships in a new minor (0.x) or major release (%s)",
		list(breaking), apiRule)
}

// CheckVersion fails when something since base breaks a client of it and
// version is not the release that may break it (a new minor in 0.x, a new
// major from 1.0): a breaking change of the contract, or a commit marked
// breaking, which is how a break of MCP, webhooks, A2A or federation shows.
func CheckVersion(changes []APIChange, commits []Commit, base, version string) error {
	breaking := breakingChanges(changes)
	marked := markedBreaking(commits)
	if (len(breaking) == 0 && len(marked) == 0) || base == "" {
		return nil
	}
	ok, err := breakingRelease(base, version)
	if err != nil || ok {
		return err
	}
	lines := make([]string, 0, len(breaking)+len(marked))
	for _, c := range breaking {
		lines = append(lines, "  "+apiLine(c))
	}
	for _, c := range marked {
		lines = append(lines, fmt.Sprintf("  %.12s %s", c.Hash, c.Subject()))
	}
	return fmt.Errorf("since %s a change breaks its clients, so %s must be a new minor (0.x) or major release (%s):\n%s",
		base, version, apiRule, strings.Join(lines, "\n"))
}

// markedBreaking returns the commits marked with `!` and `BREAKING CHANGE:`.
func markedBreaking(commits []Commit) []Commit {
	var out []Commit
	for _, c := range commits {
		if m, err := ParseText(c.Text); err == nil && m.Breaking {
			out = append(out, c)
		}
	}
	return out
}

// breakingRelease reports whether version raises base's breaking part:
// the minor in 0.x, the major from 1.0.
func breakingRelease(base, version string) (bool, error) {
	from, err := semver(base)
	if err != nil {
		return false, err
	}
	to, err := semver(version)
	if err != nil {
		return false, err
	}
	if from[0] == 0 && to[0] == 0 {
		return to[1] > from[1], nil
	}
	return to[0] > from[0], nil
}

// semver is the release's major, minor and patch; a pre-release's are
// those of its release, so a beta or an RC of a patch may not break and
// one of a new minor may.
func semver(tag string) ([3]int, error) {
	m := releaseTag.FindStringSubmatch(tag)
	if m == nil {
		m = preReleaseTag.FindStringSubmatch(tag)
	}
	if m == nil {
		return [3]int{}, fmt.Errorf("version %q is not vX.Y.Z, vX.Y.Z-beta.N or vX.Y.Z-rc.N", tag)
	}
	var v [3]int
	for i := range v {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return [3]int{}, errors.New("version " + tag + ": " + err.Error())
		}
		v[i] = n
	}
	return v, nil
}

func breakingChanges(changes []APIChange) []APIChange {
	var out []APIChange
	for _, c := range changes {
		if c.Level >= LevelBreaking {
			out = append(out, c)
		}
	}
	return out
}

func list(changes []APIChange) string {
	lines := make([]string, len(changes))
	for i, c := range changes {
		lines[i] = "  " + apiLine(c)
	}
	return strings.Join(lines, "\n")
}

// apiLine is a change as "GET /inbox: text", or the text alone for one
// that is no operation's (a schema).
func apiLine(c APIChange) string {
	if c.Operation == "" {
		return c.Text
	}
	return c.Operation + " " + c.Path + ": " + c.Text
}

// writeAPI writes the section's API changes, breaking ones first, then
// warnings, then the rest; within a level in oasdiff's order.
func writeAPI(b *strings.Builder, changes []APIChange) {
	if len(changes) == 0 {
		return
	}
	sorted := slices.Clone(changes)
	slices.SortStableFunc(sorted, func(x, y APIChange) int { return cmp.Compare(y.Level, x.Level) })
	b.WriteString("\n### API changes\n\n")
	for _, c := range sorted {
		b.WriteString("- ")
		switch c.Level {
		case LevelBreaking:
			b.WriteString("**Breaking:** ")
		case LevelWarning:
			b.WriteString("**Warning:** ")
		}
		if c.Operation != "" {
			fmt.Fprintf(b, "`%s %s`: ", c.Operation, c.Path)
		}
		b.WriteString(prose(c.Text) + "\n")
	}
}
