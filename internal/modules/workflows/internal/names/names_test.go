// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package names_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/names"
)

// A name is the instruction's first line, or "Recurring task" without
// one.
func TestANameIsTheInstructionsFirstLine(t *testing.T) {
	cases := map[string]string{"Plan my week\nin detail": "Plan my week", "  \n": "Recurring task"}
	for in, want := range cases {
		got := names.OfInstruction(in)
		if got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
