// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package people_test

import (
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
)

// harness is identity's core with its people part (Stack.People).
type harness struct{ *identitytest.Stack }

func newHarness(t *testing.T, opts ...identity.Option) *harness {
	t.Helper()
	return &harness{identitytest.NewStack(t, opts...)}
}

// changes are the events of the store but the account.created of the
// accounts a test signs up and their passkeys' notices.
func changes(h *harness) []identity.Event {
	return slices.DeleteFunc(h.Store.Events(), func(e identity.Event) bool {
		return e.Type == identity.AccountCreated || e.Type == identity.NoticeCreated || e.Type == identity.InvitesChanged
	})
}
