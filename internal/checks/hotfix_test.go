// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package checks_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// releaseRepo is an origin whose main moved past v1.0.0 (a fix, then the
// next minor), a clone with main checked out, and a worktree of the
// hotfix branch hotfix/v1.0.1 from v1.0.0, which has the fix picked
// from main with cherry-pick -x and is pushed. The worktrees' Makefile stands in for api-breaking.
type releaseRepo struct {
	t                    *testing.T
	origin, work, hotfix string
	script               string
	fix                  string // the fix on main
	env                  []string
}

// outsideMake is the environment for a make that a test starts. The tests
// run inside make (make test, and make test COVER=… in a release gate with
// STATE=…), which exports its command-line variables and passes them on in
// MAKEFLAGS: COVER made every target of the stand-in Makefile write the
// unit coverage profile the gate checks for, and STATE named another stack.
func outsideMake() []string {
	return slices.DeleteFunc(os.Environ(), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains([]string{"MAKEFLAGS", "MFLAGS", "MAKELEVEL", "MAKEOVERRIDES", "COVER", "STATE"}, name)
	})
}

func newReleaseRepo(t *testing.T) *releaseRepo {
	t.Helper()
	script, err := filepath.Abs("../../dev/release.sh")
	if err != nil {
		t.Fatal(err)
	}
	// gh stands in for GitHub: CI and the release workflow start and pass.
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\n[ \"$1 $2\" != \"run list\" ] || echo 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	r := &releaseRepo{t: t, origin: filepath.Join(dir, "origin.git"), work: filepath.Join(dir, "work"),
		hotfix: filepath.Join(dir, "hotfix"), script: script,
		env: append(outsideMake(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "GIT_AUTHOR_NAME=Ada", "GIT_AUTHOR_EMAIL=ada@example.org",
			"GIT_COMMITTER_NAME=Ada", "GIT_COMMITTER_EMAIL=ada@example.org", "GIT_CONFIG_GLOBAL=/dev/null", "RELEASE_TRAILERS=")}
	r.run(dir, "git", "init", "-q", "--bare", "-b", "main", r.origin)
	r.run(dir, "git", "clone", "-q", r.origin, r.work)
	r.write(r.work, ".gitignore", "build/\n")
	r.write(r.work, "Makefile", "api-breaking:\n\t@true\n")
	r.write(r.work, "deploy/upgrade.env", "FROM=\nSTOP=\n")
	// A release's tag holds the file, with its comments only, as real
	// tags do: a hotfix from it reads its own, never main's.
	r.write(r.work, "dev/unfinished.txt", "# what is not complete\n")
	r.run(r.work, "git", "add", ".gitignore", "Makefile", "deploy/upgrade.env", "dev/unfinished.txt")
	r.commit(r.work, "x", "1", "feat: one")
	r.run(r.work, "git", "tag", "-a", "v1.0.0", "-m", "v1.0.0")
	r.commit(r.work, "x", "2", "fix: the fix")
	r.fix = r.run(r.work, "git", "rev-parse", "HEAD")
	r.commit(r.work, "x", "3", "feat!: the next minor")
	r.run(r.work, "git", "push", "-q", "origin", "main", "v1.0.0")
	r.run(r.work, "git", "worktree", "add", "-q", "-b", "hotfix/v1.0.1", r.hotfix, "v1.0.0")
	r.run(r.hotfix, "git", "cherry-pick", "-x", "-s", r.fix)
	r.run(r.hotfix, "git", "push", "-q", "origin", "hotfix/v1.0.1")
	return r
}

func (r *releaseRepo) run(in, name string, args ...string) string {
	r.t.Helper()
	out, err := r.try(in, name, args...)
	if err != nil {
		r.t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
	}
	return out
}

// try runs the command in a process group of its own, and when the test
// ends first (a failure) kills the whole group: killing the gate's bash
// alone left make and its stand-ins running with nobody to end them.
func (r *releaseRepo) try(in, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(r.t.Context(), name, args...)
	cmd.Dir, cmd.Env = in, r.env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	// Only catches a hang: a process that left the group could keep the
	// output open after the kill.
	cmd.WaitDelay = 10 * time.Second
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func (r *releaseRepo) write(in, file, content string) {
	r.t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(in, file)), 0o750); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(in, file), []byte(content), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r *releaseRepo) commit(in, file, content, message string) {
	r.t.Helper()
	r.write(in, file, content)
	r.run(in, "git", "add", file)
	r.run(in, "git", "commit", "-q", "-s", "-m", message)
}

// release does what dev/release.sh tag does before it pushes: the gate's
// record of HEAD, the release commit of CHANGELOG.md and the tag.
func (r *releaseRepo) release(in string) {
	r.t.Helper()
	r.write(in, "build/release/gated-v1.0.1", r.run(in, "git", "rev-parse", "HEAD")+"\n")
	r.commit(in, "CHANGELOG.md", "## [1.0.1]\n", "chore(release): v1.0.1")
	r.run(in, "git", "tag", "-a", "v1.0.1", "-m", "v1.0.1")
}

// pushed reports whether origin has the tag.
func (r *releaseRepo) pushed() bool {
	_, err := r.try(r.origin, "git", "rev-parse", "-q", "--verify", "refs/tags/v1.0.1")
	return err == nil
}

// A hotfix is tagged on its branch from the release tag, in a worktree of
// its own while main is checked out in another, and dev/release.sh push
// joins it into main (.claude/skills/release, Hotfix): afterwards the tag
// is an ancestor of origin's main, so the release workflow and the hosts
// take it (ADR 0028), and main's tree is exactly what it was, since the
// fix reached main first.
func TestAHotfixJoinsMainWithoutChangingIt(t *testing.T) {
	r := newReleaseRepo(t)
	mainTree := r.run(r.work, "git", "rev-parse", "main^{tree}")
	r.release(r.hotfix)
	r.run(r.hotfix, "bash", r.script, "push", "v1.0.1")

	r.run(r.origin, "git", "merge-base", "--is-ancestor", "v1.0.1", "main")
	if got := r.run(r.origin, "git", "rev-parse", "main^{tree}"); got != mainTree {
		t.Errorf("main's tree changed: %s, was %s", got, mainTree)
	}
	if got := r.run(r.origin, "git", "log", "-1", "--format=%B", "main"); !strings.HasPrefix(got, "Merge tag 'v1.0.1'") ||
		!strings.Contains(got, "Signed-off-by: Ada <ada@example.org>") {
		t.Errorf("merge message:\n%s", got)
	}
	if got := r.run(r.work, "git", "status", "--porcelain"); got != "" {
		t.Errorf("main's worktree changed:\n%s", got)
	}
}

// When CI failed on the hotfix branch, for a download say, that branch
// holds the release commit already, and push goes on from there.
func TestAHotfixIsPushedAgainAfterCIFailed(t *testing.T) {
	r := newReleaseRepo(t)
	r.release(r.hotfix)
	r.run(r.hotfix, "git", "push", "-q", "origin", "hotfix/v1.0.1")
	r.run(r.hotfix, "bash", r.script, "push", "v1.0.1")
	if !r.pushed() {
		t.Error("the tag was not pushed")
	}
}

// A release that is out is not merged into main a second time.
func TestAHotfixIsPushedOnce(t *testing.T) {
	r := newReleaseRepo(t)
	r.release(r.hotfix)
	r.run(r.hotfix, "bash", r.script, "push", "v1.0.1")
	main := r.run(r.origin, "git", "rev-parse", "main")
	out, err := r.try(r.hotfix, "bash", r.script, "push", "v1.0.1")
	if err == nil || !strings.Contains(out, "is on main already") {
		t.Fatalf("want refused, got %v:\n%s", err, out)
	}
	if r.run(r.origin, "git", "rev-parse", "main") != main {
		t.Error("main changed")
	}
}

// push takes only a release that tag made from a gated commit on main or
// the hotfix branch, and on the hotfix branch only fixes picked from main
// one by one; anything else would reach main through the merge without
// the gate or a review.
func TestPushRefusesWhatTheGateDidNotPass(t *testing.T) {
	for name, c := range refusedPushes() {
		t.Run(name, func(t *testing.T) {
			r := newReleaseRepo(t)
			in := c.prepare(r)
			main := r.run(r.origin, "git", "rev-parse", "main")
			out, err := r.try(in, "bash", r.script, "push", "v1.0.1")
			if err == nil || !strings.Contains(out, c.want) {
				t.Fatalf("want refused with %q, got %v:\n%s", c.want, err, out)
			}
			if r.pushed() || r.run(r.origin, "git", "rev-parse", "main") != main {
				t.Error("origin changed")
			}
		})
	}
}

// refusedPush is a release push must refuse: what the refusal says, and
// how the repository gets there; prepare returns the worktree to push from.
type refusedPush struct {
	want    string
	prepare func(r *releaseRepo) string
}

// refusedPushes are the releases dev/release.sh push refuses, by name.
func refusedPushes() map[string]refusedPush {
	return map[string]refusedPush{
		"a tagged commit the gate did not pass": {"is not the commit release-notes gated", func(r *releaseRepo) string {
			r.release(r.hotfix)
			r.write(r.hotfix, "build/release/gated-v1.0.1", strings.Repeat("0", 40)+"\n")
			return r.hotfix
		}},
		"a release commit that changes code": {"changes more than CHANGELOG.md", func(r *releaseRepo) string {
			r.write(r.hotfix, "x", "4")
			r.run(r.hotfix, "git", "add", "x")
			r.release(r.hotfix)
			return r.hotfix
		}},
		"a merge": {"holds a merge", func(r *releaseRepo) string {
			r.run(r.hotfix, "git", "switch", "-q", "-c", "side")
			r.commit(r.hotfix, "y", "1", "fix: beside")
			r.run(r.hotfix, "git", "switch", "-q", "hotfix/v1.0.1")
			r.run(r.hotfix, "git", "merge", "-q", "--no-ff", "-m", "Merge branch 'side'", "side")
			r.run(r.hotfix, "git", "push", "-q", "origin", "hotfix/v1.0.1")
			r.release(r.hotfix)
			return r.hotfix
		}},
		"a commit not picked from main": {"is not a cherry-pick -x of a commit on main", func(r *releaseRepo) string {
			r.commit(r.hotfix, "y", "1", "fix: only here")
			r.run(r.hotfix, "git", "push", "-q", "origin", "hotfix/v1.0.1")
			r.release(r.hotfix)
			return r.hotfix
		}},
		"an added and reverted change named as picks": {"changes something else than", func(r *releaseRepo) string {
			picked := "\n\n(cherry picked from commit " + r.fix + ")"
			r.commit(r.hotfix, "y", "anything", "fix: the fix"+picked)
			r.run(r.hotfix, "git", "rm", "-q", "y")
			r.run(r.hotfix, "git", "commit", "-q", "-s", "-m", "fix: the fix"+picked)
			r.run(r.hotfix, "git", "push", "-q", "origin", "hotfix/v1.0.1")
			r.release(r.hotfix)
			return r.hotfix
		}},
		"a binary file named as a pick of other bytes": {"changes something else than", func(r *releaseRepo) string {
			r.commit(r.work, "b", "\x00good", "fix: a binary file")
			r.run(r.work, "git", "push", "-q", "origin", "main")
			picked := "\n\n(cherry picked from commit " + r.run(r.work, "git", "rev-parse", "HEAD") + ")"
			r.commit(r.hotfix, "b", "\x00evil", "fix: a binary file"+picked)
			r.run(r.hotfix, "git", "push", "-q", "origin", "hotfix/v1.0.1")
			r.release(r.hotfix)
			return r.hotfix
		}},
		"another branch": {"not on main", func(r *releaseRepo) string {
			r.run(r.hotfix, "git", "switch", "-q", "-c", "feature")
			r.release(r.hotfix)
			return r.hotfix
		}},
	}
}

// A release whose migrations since the last release contract the schema
// (-- contract:) must stop the release before: dev/release.sh refuses it
// unless deploy/upgrade.env names it as STOP, and takes it when it does
// (it then stops only where the gate's record is missing).
func TestAReleaseThatContractsTheSchemaMustStop(t *testing.T) {
	for stop, want := range map[string]string{
		"":       "contract the schema, so the release before must stop: set STOP=v1.1.0",
		"v1.1.0": "is not the commit release-notes gated",
	} {
		t.Run("STOP="+stop, func(t *testing.T) {
			r := newReleaseRepo(t)
			r.write(r.work, "deploy/upgrade.env", "FROM=v1.0.0\nSTOP="+stop+"\n")
			r.run(r.work, "git", "add", "deploy/upgrade.env")
			r.commit(r.work, "internal/x/migrations/00002_drop.sql", "-- contract: v1.1.0 the column is unused\n", "feat!: drop a column")
			r.run(r.work, "git", "push", "-q", "origin", "main")
			out, err := r.try(r.work, "bash", r.script, "tag", "v1.1.0")
			if err == nil || !strings.Contains(out, want) {
				t.Errorf("want refused with %q, got %v:\n%s", want, err, out)
			}
		})
	}
}

// A new minor upgrades from the latest release of the minor before (ADR
// 0033): dev/release.sh refuses one whose deploy/upgrade.env names
// another FROM or none, and takes it when FROM is that release.
func TestANewMinorUpgradesFromTheLatestReleaseBefore(t *testing.T) {
	for from, want := range map[string]string{
		"":       "set FROM=v1.0.0, not -",
		"v0.9.0": "set FROM=v1.0.0, not v0.9.0",
		"v1.0.0": "is not the commit release-notes gated",
	} {
		t.Run("FROM="+from, func(t *testing.T) {
			r := newReleaseRepo(t)
			r.commit(r.work, "deploy/upgrade.env", "FROM="+from+"\nSTOP=v1.1.0\n", "chore: the upgrade to v1.1.0")
			r.run(r.work, "git", "push", "-q", "origin", "main")
			out, err := r.try(r.work, "bash", r.script, "tag", "v1.1.0")
			if err == nil || !strings.Contains(out, want) {
				t.Errorf("want refused with %q, got %v:\n%s", want, err, out)
			}
		})
	}
}

// A release that changes the cluster's part (deploy/kubernetes/sandbox/
// cluster) since the last release must name itself as CLUSTER, which
// instances wait for: dev/release.sh refuses it otherwise.
func TestAReleaseThatChangesTheClusterPartNamesIt(t *testing.T) {
	for cluster, want := range map[string]string{
		"":       "set CLUSTER=v1.1.0 in deploy/kubernetes/upgrade.env",
		"v1.0.0": "set CLUSTER=v1.1.0 in deploy/kubernetes/upgrade.env",
		"v1.2.0": "CLUSTER v1.2.0 is newer than v1.1.0",
		"v1.1.0": "is not the commit release-notes gated",
	} {
		t.Run("CLUSTER="+cluster, func(t *testing.T) {
			r := newReleaseRepo(t)
			r.write(r.work, "deploy/upgrade.env", "FROM=v1.0.0\nSTOP=\n")
			r.write(r.work, "deploy/kubernetes/upgrade.env", "CLUSTER="+cluster+"\n")
			r.run(r.work, "git", "add", "deploy/upgrade.env", "deploy/kubernetes/upgrade.env")
			r.commit(r.work, "deploy/kubernetes/sandbox/cluster/crds/x.yaml", "kind: CustomResourceDefinition\n", "build(deps): a new CRD")
			r.run(r.work, "git", "push", "-q", "origin", "main")
			out, err := r.try(r.work, "bash", r.script, "tag", "v1.1.0")
			if err == nil || !strings.Contains(out, want) {
				t.Errorf("want refused with %q, got %v:\n%s", want, err, out)
			}
		})
	}
}

// A feature merged before it is complete holds every release back:
// dev/release.sh refuses while dev/unfinished.txt names one, and goes on
// once only its comments are left.
func TestAReleaseWaitsForAnUnfinishedFeature(t *testing.T) {
	for left, want := range map[string]string{
		"# what is not complete\nworkflows: the engine\npolls: the steps\n": "names features that are not complete:\n  workflows: the engine\n  polls: the steps",
		"# what is not complete\n\n":                                        "is not the commit release-notes gated",
	} {
		t.Run(want, func(t *testing.T) {
			r := newReleaseRepo(t)
			r.commit(r.work, "dev/unfinished.txt", left, "build: what is not complete")
			r.run(r.work, "git", "push", "-q", "origin", "main")
			out, err := r.try(r.work, "bash", r.script, "tag", "v1.0.1")
			if err == nil || !strings.Contains(out, want) {
				t.Errorf("want refused with %q, got %v:\n%s", want, err, out)
			}
		})
	}
}

// A hotfix starts from a release's tag, whose tree has no unfinished
// feature: a line main names holds back main's next release, never the
// hotfix, which goes on to the gate's later checks.
func TestAnUnfinishedFeatureOnMainHoldsNoHotfixBack(t *testing.T) {
	r := newReleaseRepo(t)
	r.commit(r.work, "dev/unfinished.txt", "workflows: the engine\n", "build: what is not complete")
	r.run(r.work, "git", "push", "-q", "origin", "main")
	out, err := r.try(r.hotfix, "bash", r.script, "tag", "v1.0.1")
	if err == nil || strings.Contains(out, "not complete") || !strings.Contains(out, "is not the commit release-notes gated") {
		t.Errorf("want refused only at the gated commit, got %v:\n%s", err, out)
	}
}
