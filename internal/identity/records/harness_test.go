// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records_test

import (
	"context"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/records"
)

// harness is identity's core with its records.
type harness struct {
	*identitytest.Stack
	records *records.Service
}

func newHarness(t *testing.T, opts ...identity.Option) *harness {
	t.Helper()
	stack := identitytest.NewStack(t, opts...)
	return &harness{Stack: stack, records: records.New(stack.Service, stack.Store)}
}

// secondAdmin invites and registers Grace, another admin.
func (h *harness) secondAdmin(admin context.Context) identity.SignedIn {
	h.T.Helper()
	invite, err := h.Invitations.Invite(admin, "grace@example.org", identity.RoleAdmin)
	if err != nil {
		h.T.Fatal(err)
	}
	grace, _ := h.Register(invite.Link, "Grace")
	return grace
}
