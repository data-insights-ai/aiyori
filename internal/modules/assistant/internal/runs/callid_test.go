// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import "testing"

// Two rounds may give their calls the same provider's id: each call has
// its own all the same, and the provider gets back the id it made.
func TestACallHasAnIDOfItsOwnBehindTheProviders(t *testing.T) {
	first := Owned([]ToolCall{{ID: "call_0_run", Name: "run"}})[0]
	second := Owned([]ToolCall{{ID: "call_0_run", Name: "run"}})[0]
	if first.ID == second.ID {
		t.Errorf("two calls share the id %s", first.ID)
	}
	for _, id := range []string{first.ID, second.ID, "call_0_run"} {
		if got := ProviderCallID(id); got != "call_0_run" {
			t.Errorf("the provider's id of %s: %s", id, got)
		}
	}
	for _, id := range []string{"", "call_0198e6f2-5c1b-7c55-9d55-0c1f7b1f2a10", "x_aiyori-", "x_aiyori-y"} {
		if got := ProviderCallID(id); got != id {
			t.Errorf("an id of the provider's alone, %q: %q", id, got)
		}
	}
}
