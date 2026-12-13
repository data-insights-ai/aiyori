// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identitytest_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
)

// The stack signs the first admin in, as a part's test starts.
func TestTheStackSignsTheFirstAdminIn(t *testing.T) {
	t.Parallel()
	s := identitytest.NewStack(t)
	p, err := identity.PrincipalFrom(s.As(s.Admin().Token))
	if err != nil || p.Role != identity.RoleAdmin {
		t.Fatalf("principal %+v, %v; want the admin", p, err)
	}
}
