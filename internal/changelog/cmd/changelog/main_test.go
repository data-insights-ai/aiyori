// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/changelog"

	"github.com/data-insights-ai/aiyori/internal/gittest"
)

// repoWith creates a repository: a first commit, tagged v0.1.0 if tagged,
// then the subjects, each signed off by someone who signed the contributor
// license agreement.
func repoWith(t *testing.T, tagged bool, subjects ...string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	git := func(args ...string) { gittest.Run(t, dir, args...) }
	git("init", "-q", "-b", "main")
	git("config", "user.name", "Test")
	git("config", "user.email", "test@example.org")
	git("commit", "-q", "--allow-empty", "--signoff", "-m", "chore: start")
	if tagged {
		git("tag", "v0.1.0")
	}
	for _, s := range subjects {
		git("commit", "-q", "--allow-empty", "--signoff", "-m", s)
	}
	signers := filepath.Join(dir, filepath.FromSlash(changelog.SignaturesFile))
	if err := os.MkdirAll(filepath.Dir(signers), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(signers, []byte("Test <test@example.org>\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// After a release the section lists the commits since its tag; the first
// release, with no tag before it, is the hand-written text alone.
func TestWriteThenNotes(t *testing.T) {
	t.Run("after a release", func(t *testing.T) {
		notes := writeThenNotes(t, true, "v0.2.0")
		if !strings.HasPrefix(notes, "By hand.\n\n### Added\n\n- **chat:** pin a thread (") || strings.Contains(notes, "tidy") {
			t.Errorf("notes:\n%s", notes)
		}
	})
	t.Run("the first release", func(t *testing.T) {
		if notes := writeThenNotes(t, false, "v0.1.0"); notes != "By hand.\n" {
			t.Errorf("notes:\n%s", notes)
		}
	})
}

func writeThenNotes(t *testing.T, tagged bool, version string) string {
	t.Helper()
	dir := repoWith(t, tagged, "feat(chat): pin a thread", "chore: tidy")
	changelog := "# Changelog\n\n## [Unreleased]\n\nBy hand.\n"
	if err := os.WriteFile(filepath.Join(dir, file), []byte(changelog), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 1, 15, 23, 0, 0, 0, time.UTC)
	if err := run(t.Context(), dir, []string{"check"}, nil, now); err != nil {
		t.Fatal(err)
	}
	if err := run(t.Context(), dir, []string{"write", version}, nil, now); err != nil {
		t.Fatal(err)
	}
	if err := run(t.Context(), dir, []string{"write", version}, nil, now); err == nil {
		t.Error("the same release is written twice")
	}
	var out strings.Builder
	if err := run(t.Context(), dir, []string{"notes", version}, &out, now); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// A pre-release's notes, a beta's or a candidate's, are the section its
// release would get, printed for its tag; CHANGELOG.md and its
// Unreleased text stay for the release.
func TestWriteOfAPreReleasePrintsItsNotes(t *testing.T) {
	for _, version := range []string{"v0.2.0-beta.1", "v0.2.0-rc.1"} {
		t.Run(version, func(t *testing.T) {
			dir := repoWith(t, true, "feat(chat): pin a thread", "chore: tidy")
			changelog := "# Changelog\n\n## [Unreleased]\n\nBy hand.\n"
			path := filepath.Join(dir, file)
			if err := os.WriteFile(path, []byte(changelog), 0o600); err != nil {
				t.Fatal(err)
			}
			var out strings.Builder
			err := run(t.Context(), dir, []string{"write", version}, &out, time.Now())
			if err != nil || !strings.HasPrefix(out.String(), "By hand.\n\n### Added\n\n- **chat:** pin a thread (") || strings.Contains(out.String(), "## [") {
				t.Errorf("write: %v\n%s", err, out.String())
			}
			got, err := os.ReadFile(path)
			if err != nil || string(got) != changelog {
				t.Errorf("CHANGELOG.md changed (%v):\n%s", err, got)
			}
		})
	}
	for _, version := range []string{"v0.2.0-rc.0", "v0.2.0-beta.0", "v0.2.0-alpha.1"} {
		dir := repoWith(t, true, "feat(chat): pin a thread")
		var out strings.Builder
		err := run(t.Context(), dir, []string{"write", version}, &out, time.Now())
		if err == nil {
			t.Errorf("wrote the notes of %s", version)
		}
	}
}

func TestCheckFailsOnACommitThatIsNotConventional(t *testing.T) {
	dir := repoWith(t, false, "feat: fine", "Not fine")
	err := run(t.Context(), dir, []string{"check"}, nil, time.Now())
	if err == nil || !strings.Contains(err.Error(), `"Not fine"`) {
		t.Errorf("check: %v", err)
	}
}

func TestMessageChecksTheHooksFile(t *testing.T) {
	dir := t.TempDir()
	msg := filepath.Join(dir, "COMMIT_EDITMSG")
	if err := os.WriteFile(msg, []byte("Keep the draft\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run(t.Context(), dir, []string{"message", msg}, nil, time.Now()); err == nil {
		t.Error("a message that is not conventional passes")
	}
	if err := os.WriteFile(msg, []byte("fix(web): keep the draft\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run(t.Context(), dir, []string{"message", msg}, nil, time.Now()); err != nil {
		t.Error(err)
	}
}

func TestUsage(t *testing.T) {
	for _, args := range [][]string{
		nil, {"check", "x"}, {"write"}, {"api", "a"}, {"api", "a", "b", "c", "d"}, {"base", "x"}, {"notes", "a", "b"}, {"other", "x"},
	} {
		if err := run(t.Context(), t.TempDir(), args, nil, time.Now()); !errors.Is(err, errUsage) {
			t.Errorf("%v: %v", args, err)
		}
	}
}

// make api-breaking: a break since v0.1.0 fails until a commit that
// changes api/ marks it, and then only a version that may break passes;
// write lists it.
func TestAPIBreakNeedsAMarkedCommitAndANewMinor(t *testing.T) {
	changes := `[{"id":"api-path-removed-without-deprecation","text":"api path removed without deprecation",` +
		`"level":3,"operation":"GET","path":"/integration-hosts"}]`
	unmarked := repoWith(t, true, "feat(chat): pin a thread")
	elsewhere := repoWith(t, true, "feat(deploy)!: one network\n\nBREAKING CHANGE: recreate the stack")
	marked := repoWith(t, true)
	if err := os.MkdirAll(filepath.Join(marked, "api"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(marked, "api", "core.yaml"), []byte("paths: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gittest.Run(t, marked, "add", "api/core.yaml")
	gittest.Run(t, marked, "commit", "-q", "--signoff", "-m", "feat(hosts)!: one list of internal hosts\n\nBREAKING CHANGE: read /workspace/internal-hosts")
	for _, dir := range []string{unmarked, elsewhere, marked} {
		if err := os.WriteFile(filepath.Join(dir, "changes.json"), []byte(changes), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	api := func(dir string, version ...string) error {
		return run(t.Context(), dir, append([]string{"api", "v0.1.0", "changes.json"}, version...), nil, time.Now())
	}
	if err := api(unmarked); err == nil || !strings.Contains(err.Error(), "GET /integration-hosts") {
		t.Errorf("an unmarked break: %v", err)
	}
	if err := api(elsewhere); err == nil {
		t.Error("a marker on a commit outside api/ lets a break of the API pass")
	}
	if err := api(marked); err != nil {
		t.Errorf("a marked break: %v", err)
	}
	if err := api(marked, "v0.1.1"); err == nil {
		t.Error("a patch release ships a break")
	}
	if err := api(marked, "v0.2.0"); err != nil {
		t.Errorf("a new minor: %v", err)
	}
	if err := os.WriteFile(filepath.Join(marked, file), []byte("# Changelog\n\n## [Unreleased]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run(t.Context(), marked, []string{"write", "v0.2.0", "changes.json"}, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(filepath.Join(marked, file))
	if err != nil || !strings.Contains(string(text), "### API changes\n\n- **Breaking:** `GET /integration-hosts`") {
		t.Errorf("changelog:\n%s", text)
	}
}

// changelog base names the tag oasdiff and the checks start from, an
// empty line before the first release, and refuses a shallow clone that
// cannot see it rather than check nothing.
func TestBaseRefusesAShallowClone(t *testing.T) {
	tagged := repoWith(t, true, "feat(chat): pin a thread")
	var out strings.Builder
	if err := run(t.Context(), tagged, []string{"base"}, &out, time.Now()); err != nil || out.String() != "v0.1.0\n" {
		t.Errorf("base %q, %v", out.String(), err)
	}
	// A new repository (one squashed commit, no tag) before its first
	// release: no base, and a break is nothing to compare against.
	first := repoWith(t, false, "feat(hosts)!: one list of internal hosts\n\nBREAKING CHANGE: read /workspace/internal-hosts")
	out.Reset()
	if err := run(t.Context(), first, []string{"base"}, &out, time.Now()); err != nil || out.String() != "\n" {
		t.Errorf("before the first release: base %q, %v", out.String(), err)
	}
	if err := os.WriteFile(filepath.Join(first, "changes.json"), []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run(t.Context(), first, []string{"api", "", "changes.json", "v0.2.0"}, nil, time.Now()); err != nil {
		t.Errorf("before the first release: %v", err)
	}
	shallow := filepath.Join(t.TempDir(), "shallow")
	gittest.Run(t, tagged, "clone", "-q", "--depth", "1", "file://"+tagged, shallow)
	err := run(t.Context(), shallow, []string{"base"}, io.Discard, time.Now())
	if err == nil || !strings.Contains(err.Error(), "shallow") {
		t.Errorf("a shallow clone: %v", err)
	}
}
