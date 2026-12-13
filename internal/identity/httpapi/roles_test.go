// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Every role of the contract is known to identity and has a decision on
// who grants it: only member is a role a non-admin may give. A role added
// to the contract fails here until it is decided.
func TestEveryRoleHasADecisionOnWhoGrantsIt(t *testing.T) {
	decided := map[identity.Role]bool{ // whether only an admin grants it
		identity.RoleMember: false, identity.RoleAdmin: true, identity.RoleGuest: true, identity.RoleCompliance: true,
	}
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	roles := spec.Components.Schemas["Role"].Value.Enum
	if len(roles) != len(decided) {
		t.Errorf("the contract has %d roles, %d are decided", len(roles), len(decided))
	}
	for _, v := range roles {
		role := identity.Role(v.(string))
		needsAdmin, ok := decided[role]
		if !ok || !role.Valid() {
			t.Errorf("role %q has no decision", role)
			continue
		}
		if role.NeedsAdminToGrant() != needsAdmin {
			t.Errorf("role %q: NeedsAdminToGrant = %v, decided %v", role, role.NeedsAdminToGrant(), needsAdmin)
		}
	}
}
