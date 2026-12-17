// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// A channel follows the workspace's default until its owners choose; a
// workspace held to propose makes every channel propose, whatever it
// chose.
func TestAChannelsAutonomyIsItsOwnUnlessTheWorkspaceHoldsIt(t *testing.T) {
	act, propose := identity.AutonomyAct, identity.AutonomyPropose
	for name, tc := range map[string]struct {
		w    identity.Workspace
		own  identity.Autonomy
		want identity.Autonomy
	}{
		"a new workspace":                  {identity.Workspace{}, "", act},
		"the workspace's default":          {identity.Workspace{DefaultAutonomy: propose}, "", propose},
		"the channel's own over a default": {identity.Workspace{DefaultAutonomy: propose}, act, act},
		"a channel that proposes":          {identity.Workspace{}, propose, propose},
		"held over a channel's act":        {identity.Workspace{AutonomyHeld: true}, act, propose},
	} {
		if got := tc.w.AutonomyOf(tc.own); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

// Propose on either side wins.
func TestProposeOnEitherSideWins(t *testing.T) {
	act, propose := identity.AutonomyAct, identity.AutonomyPropose
	for _, tc := range []struct{ a, b, want identity.Autonomy }{
		{act, act, act}, {act, propose, propose}, {propose, act, propose}, {propose, propose, propose}, {"", act, act},
	} {
		if got := identity.Stricter(tc.a, tc.b); got != tc.want {
			t.Errorf("%q and %q: %q, want %q", tc.a, tc.b, got, tc.want)
		}
	}
}
