// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// The root derives the runtime as its part does: keys never make an
// integration's account external.
func TestRuntimeOfAnAccount(t *testing.T) {
	external := invocations.Account{Kind: identity.KindService, Webhook: true, OptedIn: true}
	got := invocations.RuntimeOf(external)
	if got != invocations.RuntimeExternal {
		t.Errorf("an opted-in service account is %q", got)
	}
	external.Integration = true
	got = invocations.RuntimeOf(external)
	if got != invocations.RuntimeNone {
		t.Errorf("an integration's account is %q", got)
	}
}
