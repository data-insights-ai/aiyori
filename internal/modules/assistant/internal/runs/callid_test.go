// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"strings"
	"testing"
)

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
	for _, id := range []string{"", "call_0198e6f2-5c1b-7c55-9d55-0c1f7b1f2a10", "x-ai", "x-aiABC", "x-aiabcdefg"} {
		if got := ProviderCallID(id); got != id {
			t.Errorf("an id of the provider's alone, %q: %q", id, got)
		}
	}
}

// OpenAI's chat API refuses an id over 40 characters and others one over
// 64: the ids providers make stay within the first, any id within the
// second, and calls whose own ids are longer still differ.
func TestAnOwnedIDStaysShort(t *testing.T) {
	openAI, anthropic := "call_"+strings.Repeat("a", 24), "toolu_"+strings.Repeat("a", 24)
	for id, most := range map[string]int{openAI: 40, anthropic: 40, strings.Repeat("a", 54): 64, "call_0_" + strings.Repeat("n", 64): 64} {
		calls := Owned([]ToolCall{{ID: id}, {ID: id}})
		if len(calls[0].ID) > most || calls[0].ID == calls[1].ID {
			t.Errorf("%s became %s and %s", id, calls[0].ID, calls[1].ID)
		}
	}
	long := Owned([]ToolCall{{ID: "call_0_" + strings.Repeat("n", 64)}, {ID: "call_1_" + strings.Repeat("n", 64)}})
	if a, b := ProviderCallID(long[0].ID), ProviderCallID(long[1].ID); a == b || len(a) > 64 {
		t.Errorf("the provider reads %s and %s", a, b)
	}
}
