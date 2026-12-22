// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package names_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/names"
)

// A name is the instruction's first line, or "Recurring task" without
// one; a number after it keeps it within the longest name.
func TestANameIsTheFirstLineWithANumberWithinTheLimit(t *testing.T) {
	cases := map[string]string{"Plan my week\nin detail": "Plan my week", "  \n": "Recurring task"}
	for in, want := range cases {
		got := names.OfInstruction(in)
		if got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if got := names.Numbered("Digest", 1); got != "Digest" {
		t.Errorf("first: %q", got)
	}
	long := strings.Repeat("x", workflows.MaxNameLen)
	got := names.Numbered(long, 12)
	if utf8.RuneCountInString(got) != workflows.MaxNameLen || !strings.HasSuffix(got, " (12)") {
		t.Errorf("numbered: %q", got)
	}
}
