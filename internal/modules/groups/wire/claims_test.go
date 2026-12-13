// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"testing"
	"uuid"
)

// countedClaims counts the sign-ins whose claims reached the module.
type countedClaims struct{ applied int }

func (c *countedClaims) ApplyClaims(context.Context, uuid.UUID, uuid.UUID, []string, bool) error {
	c.applied++
	return nil
}

// A sign-in while the groups module is switched off changes no group;
// once it is back on, the claims apply again.
func TestASignInChangesNoGroupWhileTheModuleIsOff(t *testing.T) {
	t.Parallel()
	on, counted := false, &countedClaims{}
	port := switchedClaims{on: func() bool { return on }, claims: counted}
	err := port.ApplyClaims(t.Context(), uuid.New(), uuid.New(), []string{"staff"}, false)
	if err != nil || counted.applied != 0 {
		t.Errorf("off: applied %d, %v; want none", counted.applied, err)
	}
	on = true
	err = port.ApplyClaims(t.Context(), uuid.New(), uuid.New(), []string{"staff"}, false)
	if err != nil || counted.applied != 1 {
		t.Errorf("on: applied %d, %v; want one", counted.applied, err)
	}
}
