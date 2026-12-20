// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package changelog_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/changelog"

	"github.com/data-insights-ai/aiyori/internal/gittest"
)

// gitRepo creates a repository with a commit per subject, tagging after
// the subjects in tags. It runs git without the user's configuration, so
// no signing or hook applies.
func gitRepo(t *testing.T, subjects []string, tags map[int]string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	git := func(args ...string) { gittest.Run(t, dir, args...) }
	git("init", "-q", "-b", "main")
	git("config", "user.name", "Test")
	git("config", "user.email", "test@example.org")
	for i, s := range subjects {
		git("commit", "-q", "--allow-empty", "-m", s, "-m", "Why.")
		if tag, ok := tags[i]; ok {
			git("tag", tag)
		}
	}
	return dir
}

func TestUnreleasedStartsAtTheNewestReleaseTag(t *testing.T) {
	dir := gitRepo(t, []string{"Old style", "feat: one", "fix: two", "feat(chat): three"},
		map[int]string{0: "v0.1.0", 1: "v0.10.0", 2: "not-a-release"})
	repo := changelog.Repository{Dir: dir}
	base, err := repo.Base(t.Context())
	if err != nil || base != "v0.10.0" {
		t.Fatalf("base %q, %v", base, err)
	}
	commits, err := repo.Unreleased(t.Context(), base)
	if err != nil {
		t.Fatal(err)
	}
	if len(commits) != 2 || commits[0].Subject() != "fix: two" || commits[0].Author != "Test <test@example.org>" ||
		commits[1].Text != "feat(chat): three\n\nWhy." {
		t.Errorf("got %+v", commits)
	}
}

// A pre-release is no base: the next pre-release and the release
// list, and check the API against, everything since the last release.
func TestAPreReleaseIsNoBase(t *testing.T) {
	dir := gitRepo(t, []string{"feat: one", "feat!: two", "fix: three", "fix: four"},
		map[int]string{0: "v0.4.7", 1: "v0.5.0-beta.1", 2: "v0.5.0-rc.1", 3: "v0.5.0-rc.2"})
	repo := changelog.Repository{Dir: dir}
	base, err := repo.Base(t.Context())
	if err != nil || base != "v0.4.7" {
		t.Fatalf("base %q, %v", base, err)
	}
}

func TestWithoutATagEveryCommitIsUnreleased(t *testing.T) {
	dir := gitRepo(t, []string{"Old style", "feat: one"}, nil)
	repo := changelog.Repository{Dir: dir}
	base, err := repo.Base(t.Context())
	if err != nil || base != "" {
		t.Fatalf("base %q, %v", base, err)
	}
	commits, err := repo.Unreleased(t.Context(), base)
	if err != nil {
		t.Fatal(err)
	}
	if len(commits) != 2 || commits[0].Subject() != "Old style" || commits[1].Subject() != "feat: one" {
		t.Errorf("got %+v, want both commits, oldest first", commits)
	}
}

// The API check counts a breaking marker only on a commit that changed
// api/, so each commit carries its files.
func TestUnreleasedListsEachCommitsFiles(t *testing.T) {
	dir := gitRepo(t, []string{"chore: start"}, map[int]string{0: "v0.1.0"})
	if err := os.MkdirAll(filepath.Join(dir, "api"), 0o750); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"api/core.yaml", "README.md"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gittest.Run(t, dir, "add", ".")
	gittest.Run(t, dir, "commit", "-q", "-m", "feat: both")
	gittest.Run(t, dir, "commit", "-q", "--allow-empty", "-m", "chore: nothing")
	// A rename lists both paths: the file it removes is not hidden.
	gittest.Run(t, dir, "mv", "README.md", "go.sum")
	gittest.Run(t, dir, "commit", "-q", "-m", "build(deps): moved")
	commits, err := changelog.Repository{Dir: dir}.Unreleased(t.Context(), "v0.1.0")
	if err != nil {
		t.Fatal(err)
	}
	if len(commits) != 3 || !slices.Equal(commits[0].Files, []string{"README.md", "api/core.yaml"}) || commits[1].Files != nil ||
		!slices.Equal(commits[2].Files, []string{"README.md", "go.sum"}) {
		t.Errorf("got %+v", commits)
	}
}

func TestUnreleasedReadsAMessageWithSeparatorsAsItsOwnCommit(t *testing.T) {
	dir := gitRepo(t, []string{"chore: start"}, map[int]string{0: "v0.1.0"})
	if err := os.WriteFile(filepath.Join(dir, "x.go"), []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gittest.Run(t, dir, "add", ".")
	// A parser that split one log on \x1e and \x1f dropped this commit and
	// read a second one under Dependabot's name from its message.
	forged := "feat: unsigned\n\n\x1edeadbeef\x1f" + changelog.Dependabot + "\x1fbuild(deps): bump\x1f\ngo.mod\n"
	gittest.Run(t, dir, "commit", "-q", "--cleanup=verbatim", "-m", forged)
	commits, err := changelog.Repository{Dir: dir}.Unreleased(t.Context(), "v0.1.0")
	if err != nil {
		t.Fatal(err)
	}
	if len(commits) != 1 || commits[0].Author != "Test <test@example.org>" || commits[0].Subject() != "feat: unsigned" ||
		!slices.Equal(commits[0].Files, []string{"x.go"}) {
		t.Errorf("got %+v", commits)
	}
}
