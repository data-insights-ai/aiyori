// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package checks_test

import "testing"

// A release candidate of the next minor on main (vX.Y.Z-rc.N) is no
// release a hotfix follows: the hotfix of the latest release is still
// that release's next patch, and joins main.
func TestACandidateHoldsNoHotfixBack(t *testing.T) {
	r := newReleaseRepo(t)
	r.run(r.work, "git", "tag", "-a", "v1.1.0-rc.1", "-m", "v1.1.0-rc.1")
	r.run(r.work, "git", "push", "-q", "origin", "v1.1.0-rc.1")
	r.release(r.hotfix)
	out, err := r.try(r.hotfix, "bash", r.script, "push", "v1.0.1")
	if err != nil || !r.pushed() {
		t.Errorf("hotfix v1.0.1 refused next to v1.1.0-rc.1: %v\n%s", err, out)
	}
}
