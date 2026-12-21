// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package checks_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// candidateRepo is newReleaseRepo with main ready for v1.1.0, the next
// minor: its upgrade.env upgrades from v1.0.0.
func candidateRepo(t *testing.T) *releaseRepo {
	t.Helper()
	r := newReleaseRepo(t)
	r.commit(r.work, "deploy/upgrade.env", "FROM=v1.0.0\nSTOP=\n", "chore: the upgrade to v1.1.0")
	r.run(r.work, "git", "push", "-q", "origin", "main")
	return r
}

// gate records HEAD as the commit release-notes gated for version, with
// notes as a candidate's (none when empty).
func (r *releaseRepo) gate(in, version, notes string) {
	r.t.Helper()
	r.write(in, "build/release/gated-"+version, r.run(in, "git", "rev-parse", "HEAD")+"\n")
	if notes != "" {
		r.write(in, "build/release/notes-"+version+".md", notes)
	}
}

// A release candidate is tagged on the gated head of main as it is: no
// release commit and no section of CHANGELOG.md, its notes in the
// annotated tag, whose "### " headings stay, and only the tag pushed.
func TestACandidateIsTaggedOnMainWithItsNotes(t *testing.T) {
	r := candidateRepo(t)
	main := r.run(r.origin, "git", "rev-parse", "main")
	notes := "By hand.\n\n### Added\n\n- **chat:** pin a thread (abc)\n"
	r.gate(r.work, "v1.1.0-rc.1", notes)
	r.run(r.work, "bash", r.script, "tag", "v1.1.0-rc.1")

	if got := r.run(r.origin, "git", "rev-parse", "v1.1.0-rc.1^{commit}"); got != main {
		t.Errorf("the candidate tags %s, not main's head %s", got, main)
	}
	if got := r.run(r.origin, "git", "rev-parse", "main"); got != main {
		t.Errorf("main moved to %s", got)
	}
	if got := r.run(r.origin, "git", "for-each-ref", "--format=%(contents)", "refs/tags/v1.1.0-rc.1"); got != "v1.1.0-rc.1\n\n"+strings.TrimSpace(notes) {
		t.Errorf("the tag's message:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(r.work, "CHANGELOG.md")); err == nil {
		t.Error("the candidate wrote CHANGELOG.md")
	}
}

// Only vX.Y.Z-beta.N and vX.Y.Z-rc.N with N from 1, on main, before its
// release and after its pre-releases tagged before (no beta after a
// candidate), and checked as its release: an RC of a new
// minor upgrades from the latest release before and names a contraction
// as STOP of its release. A release, and a candidate as its release, is
// newer than the last release, which hosts would otherwise downgrade.
func TestACandidateIsRefusedWhereItsReleaseWouldBe(t *testing.T) {
	for name, c := range map[string]struct {
		version, want string
		prepare       func(r *releaseRepo) string
	}{
		"rc.0":                            {"v1.1.0-rc.0", "usage:", nil},
		"beta.0":                          {"v1.1.0-beta.0", "usage:", nil},
		"another form":                    {"v1.1.0-alpha.1", "usage:", nil},
		"a beta of a release":             {"v1.0.0-beta.1", "v1.0.0 is released", nil},
		"a candidate of a release":        {"v1.0.0-rc.1", "v1.0.0 is released", nil},
		"a candidate of an older release": {"v0.9.1-rc.1", "v0.9.1-rc.1 is not newer than the last release v1.0.0", nil},
		"an older release":                {"v0.9.1", "v0.9.1 is not newer than the last release v1.0.0", nil},
		"before a candidate tagged before": {"v1.1.0-rc.1", "v1.1.0-rc.2 exists", func(r *releaseRepo) string {
			r.run(r.work, "git", "tag", "-a", "v1.1.0-rc.2", "-m", "v1.1.0-rc.2")
			return r.work
		}},
		"before a beta tagged before": {"v1.1.0-beta.1", "v1.1.0-beta.2 exists", func(r *releaseRepo) string {
			r.run(r.work, "git", "tag", "-a", "v1.1.0-beta.2", "-m", "v1.1.0-beta.2")
			return r.work
		}},
		"a beta after a candidate": {"v1.1.0-beta.3", "v1.1.0 takes no beta after its first candidate", func(r *releaseRepo) string {
			r.run(r.work, "git", "tag", "-a", "v1.1.0-rc.1", "-m", "v1.1.0-rc.1")
			return r.work
		}},
		"without notes": {"v1.1.0-rc.1", "no notes in build/release/notes-v1.1.0-rc.1.md", func(r *releaseRepo) string {
			r.gate(r.work, "v1.1.0-rc.1", "")
			return r.work
		}},
		"a hotfix": {"v1.0.1-rc.1", "a hotfix is a release vX.Y.Z, not a pre-release", func(r *releaseRepo) string {
			r.run(r.hotfix, "git", "switch", "-q", "-c", "hotfix/v1.0.1-rc.1")
			return r.hotfix
		}},
		"a new minor from another release": {"v1.1.0-rc.1", "set FROM=v1.0.0, not v0.9.0", func(r *releaseRepo) string {
			r.commit(r.work, "deploy/upgrade.env", "FROM=v0.9.0\nSTOP=\n", "chore: the upgrade")
			r.run(r.work, "git", "push", "-q", "origin", "main")
			return r.work
		}},
		"a contraction without STOP": {"v1.1.0-rc.1", "set STOP=v1.1.0 in deploy/upgrade.env", func(r *releaseRepo) string {
			r.commit(r.work, "internal/x/migrations/00002_drop.sql", "-- contract: v1.1.0 the column is unused\n", "feat!: drop a column")
			r.run(r.work, "git", "push", "-q", "origin", "main")
			return r.work
		}},
	} {
		t.Run(name, func(t *testing.T) {
			r := candidateRepo(t)
			in := r.work
			if c.prepare != nil {
				in = c.prepare(r)
			}
			out, err := r.try(in, "bash", r.script, "tag", c.version)
			if err == nil || !strings.Contains(out, c.want) {
				t.Errorf("want refused with %q, got %v:\n%s", c.want, err, out)
			}
			if _, err := r.try(r.origin, "git", "rev-parse", "-q", "--verify", "refs/tags/"+c.version); err == nil {
				t.Error("pushed the tag")
			}
		})
	}
}

// A candidate is never the last release: the release after it, and a
// hotfix of the release before, are checked against the last release.
func TestACandidateIsNoLastRelease(t *testing.T) {
	r := candidateRepo(t)
	r.gate(r.work, "v1.1.0-rc.1", "By hand.\n")
	r.run(r.work, "bash", r.script, "tag", "v1.1.0-rc.1")
	r.run(r.work, "git", "fetch", "-q", "--tags", "origin")
	for _, in := range []struct{ dir, version string }{{r.work, "v1.1.0"}, {r.hotfix, "v1.0.1"}} {
		out, err := r.try(in.dir, "bash", r.script, "tag", in.version)
		if err == nil || !strings.Contains(out, "is not the commit release-notes gated") {
			t.Errorf("%s: want refused only at the gated commit, got %v:\n%s", in.version, err, out)
		}
	}
}

// A beta is tagged like a candidate, and the first candidate follows the
// betas of its version.
func TestACandidateFollowsABeta(t *testing.T) {
	r := candidateRepo(t)
	for _, version := range []string{"v1.1.0-beta.1", "v1.1.0-beta.2", "v1.1.0-rc.1"} {
		r.gate(r.work, version, "By hand.\n")
		out, err := r.try(r.work, "bash", r.script, "tag", version)
		if err != nil {
			t.Fatalf("%s refused: %v\n%s", version, err, out)
		}
		if got := r.run(r.origin, "git", "for-each-ref", "--format=%(contents)", "refs/tags/"+version); got != version+"\n\nBy hand." {
			t.Errorf("the tag's message of %s:\n%s", version, got)
		}
	}
}

// Notes a GitHub release cannot hold are refused before the tag, a
// candidate's and a release's CHANGELOG.md section alike: once pushed, the
// tag's text is fixed.
func TestNotesThatDoNotFitAGitHubReleaseAreRefused(t *testing.T) {
	long := strings.Repeat("- a change\n", 12000)
	for version, prepare := range map[string]func(r *releaseRepo){
		"v1.1.0-rc.1": func(r *releaseRepo) { r.gate(r.work, "v1.1.0-rc.1", long) },
		"v1.0.1": func(r *releaseRepo) {
			r.gate(r.work, "v1.0.1", "")
			r.write(r.work, "CHANGELOG.md", "## [1.0.1]\n\n"+long+"## [1.0.0]\n")
		},
	} {
		t.Run(version, func(t *testing.T) {
			r := candidateRepo(t)
			prepare(r)
			out, err := r.try(r.work, "bash", r.script, "tag", version)
			if err == nil || !strings.Contains(out, "a GitHub release takes 125000") {
				t.Errorf("want refused for its length, got %v:\n%s", err, out)
			}
			for _, repo := range []string{r.work, r.origin} {
				_, err = r.try(repo, "git", "rev-parse", "-q", "--verify", "refs/tags/"+version)
				if err == nil {
					t.Errorf("tagged %s in %s", version, repo)
				}
			}
		})
	}
}
