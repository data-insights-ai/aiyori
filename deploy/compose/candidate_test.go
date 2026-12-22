// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compose_test

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Releases order by semver, a pre-release before its release and after
// the release before it, betas before candidates (deploy/upgrade.sh older), which FROM,
// STOP and the cluster's record compare by.
func TestOlderOrdersPreReleasesBeforeTheirRelease(t *testing.T) {
	t.Parallel()
	ordered := []string{
		"v0.4.7", "v0.4.10", "v0.5.0-beta.1", "v0.5.0-beta.2", "v0.5.0-beta.10",
		"v0.5.0-rc.1", "v0.5.0-rc.2", "v0.5.0-rc.10", "v0.5.0", "v0.5.1-beta.3", "v0.5.1-rc.1", "v0.5.1", "v1.0.0-beta.1", "v1.0.0-rc.1",
	}
	for i, a := range ordered {
		for j, b := range ordered {
			got := older(t, a, b)
			if got != (i < j) {
				t.Errorf("older %s %s = %v, want %v", a, b, got, i < j)
			}
		}
	}
}

func older(t *testing.T, a, b string) bool {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "sh", "-c", `. "$1"; older "$2" "$3"`, "_", "../upgrade.sh", a, b)
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if len(out) > 0 || (err != nil && !errors.As(err, &exit)) {
		t.Fatalf("older %s %s: %v\n%s", a, b, err, out)
	}
	return err == nil
}

// A pre-release, a beta vX.Y.Z-beta.N or a candidate vX.Y.Z-rc.N, is
// verified, deployed, recorded and rolled back as a release. A host on a
// pre-release is older than its release, so a STOP of that release stops
// it again (the safe side), and FROM refuses a host on a pre-release of
// the release it names.
func TestDeployTakesAPreRelease(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		u    upgrade
		stop bool
	}{
		"a beta over the release before":          {upgrade{tag: "v1.0.0-beta.1", running: "v0.9.3", upgradeEnv: "FROM=v0.9.0\nSTOP=v1.0.0\n"}, true},
		"a candidate over a beta":                 {upgrade{tag: "v1.0.0-rc.1", running: "v1.0.0-beta.2", upgradeEnv: "FROM=v0.9.0\nSTOP=\n"}, false},
		"a candidate over the release before":     {upgrade{tag: "v1.0.0-rc.1", running: "v0.9.3", upgradeEnv: "FROM=v0.9.0\nSTOP=v1.0.0\n"}, true},
		"the next candidate":                      {upgrade{tag: "v1.0.0-rc.2", running: "v1.0.0-rc.1", upgradeEnv: "FROM=v0.9.0\nSTOP=v1.0.0\n"}, true},
		"the release over its candidate":          {upgrade{tag: "v1.0.0", running: "v1.0.0-rc.2", upgradeEnv: "FROM=v0.9.0\nSTOP=v1.0.0\n"}, true},
		"a candidate of the patch after STOP":     {upgrade{tag: "v1.0.1-rc.1", running: "v1.0.0", upgradeEnv: "FROM=v0.9.0\nSTOP=v1.0.0\n"}, false},
		"the release over its candidate, no STOP": {upgrade{tag: "v1.0.0", running: "v1.0.0-rc.1", upgradeEnv: "FROM=v0.9.0\nSTOP=\n"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c.u.wantOK = true
			root, _, _ := c.u.run(t)
			if stopped := strings.HasPrefix(composeCalls(t, root), "stop api work\n"); stopped != c.stop {
				t.Errorf("stopped the roles %v, want %v", stopped, c.stop)
			}
			assertFile(t, filepath.Join(root, "deploy", "compose", ".state", "release"), c.u.tag+"\n")
		})
	}
}

// A candidate that fails rolls back to the release before, whose record
// comes back; one on a host older than FROM is refused before anything
// changes, also when the host runs a candidate of FROM.
func TestDeployRollsBackOrRefusesAReleaseCandidate(t *testing.T) {
	t.Parallel()
	root, _, out := upgrade{tag: "v1.0.0-rc.2", running: "v1.0.0-rc.1", upgradeEnv: "FROM=v0.9.0\nSTOP=\n", smokeFails: true}.run(t)
	if !strings.Contains(out, "rolled back; the release before runs again") {
		t.Fatalf("did not roll back:\n%s", out)
	}
	assertFile(t, filepath.Join(root, "deploy", "compose", ".state", "release"), "v1.0.0-rc.1\n")

	root, _, out = upgrade{tag: "v1.0.0", running: "v0.9.0-rc.1", upgradeEnv: "FROM=v0.9.0\nSTOP=\n"}.run(t)
	if !strings.Contains(out, "v0.9.0-rc.1 is older than v0.9.0") {
		t.Errorf("did not refuse the host on a candidate of FROM:\n%s", out)
	}
	if calls := composeCalls(t, root); calls != "" {
		t.Errorf("ran Compose:\n%s", calls)
	}
}

// Only vX.Y.Z, vX.Y.Z-beta.N and vX.Y.Z-rc.N with N from 1 are tags: no other
// pre-release, and nothing that could read as an option or a path.
func TestDeployRefusesAnyOtherPreRelease(t *testing.T) {
	t.Parallel()
	_, host := newHost(t, "OLD")
	for _, tag := range []string{
		"v1.0.0-rc.0", "v1.0.0-rc.01", "v1.0.0-rc", "v1.0.0-beta.0", "v1.0.0-beta", "v1.0.0-alpha.1", "v1.0.0-beta.1.rc.1",
		"v1.0.0-RC.1", "v1.0.0-rc.1.2", "v1.0.0+rc.1", "v1.0.0-rc.1\nv1.0.0",
	} {
		cmd := exec.CommandContext(t.Context(), filepath.Join(host, "deploy.sh"), "verify", tag, t.TempDir())
		out, err := cmd.CombinedOutput()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 2 || !strings.Contains(string(out), "usage:") {
			t.Errorf("%q: %v, want the usage:\n%s", tag, err, out)
		}
	}
}
