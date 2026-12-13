// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import "testing"

// A call's hash is its tool and input, whatever the order of the input's
// keys, its id or signature; another input or tool is another hash.
func TestACallsHashNamesItsToolAndInput(t *testing.T) {
	t.Parallel()
	a := ToolCall{ID: "1", Name: "drive_search", Input: map[string]any{"q": "offer", "n": 3, "deep": map[string]any{"b": 1, "a": 2}}}
	b := ToolCall{ID: "2", Name: "drive_search", Signature: "s", Input: map[string]any{"deep": map[string]any{"a": 2, "b": 1}, "n": 3, "q": "offer"}}
	if a.Hash() != b.Hash() || len(a.Hash()) != 64 {
		t.Errorf("%s %s", a.Hash(), b.Hash())
	}
	for _, other := range []ToolCall{{Name: "drive_search", Input: map[string]any{"q": "salaries"}}, {Name: "drive_read", Input: a.Input}} {
		if other.Hash() == a.Hash() {
			t.Errorf("%+v has the same hash", other)
		}
	}
}
