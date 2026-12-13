// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package gittest_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/gittest"
)

// Inside a worktree's git operation GIT_DIR names the worktree's git
// directory; a plain `git init` of a test's folder then turned the main
// repository bare. Run leaves it as it was.
func TestRunLeavesTheRepositoryOfTheGitOperationAlone(t *testing.T) {
	root := t.TempDir()
	main, tree := filepath.Join(root, "main"), filepath.Join(root, "tree")
	gittest.Run(t, root, "init", "-q", main)
	gittest.Run(t, main, "-c", "user.name=T", "-c", "user.email=t@example.org", "commit", "-q", "--allow-empty", "-m", "start")
	gittest.Run(t, main, "worktree", "add", "-q", tree, "-b", "tree")
	t.Setenv("GIT_DIR", filepath.Join(main, ".git", "worktrees", "tree"))

	other := filepath.Join(root, "other")
	gittest.Run(t, root, "init", "-q", other)

	out, err := gittest.Command(t, main, "config", "--get", "core.bare").Output()
	if err != nil || strings.TrimSpace(string(out)) != "false" {
		t.Fatalf("the worktree's repository has core.bare %q (%v), want false", out, err)
	}
	if _, err := gittest.Command(t, other, "rev-parse", "--git-dir").Output(); err != nil {
		t.Fatalf("the test's folder is no repository: %v", err)
	}
}
