// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package maybe_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/maybe"
)

func TestAMissingValueIsTheZeroValue(t *testing.T) {
	if got := maybe.Value[string](nil); got != "" {
		t.Errorf("nil: %q", got)
	}
	if got := maybe.Value(new(42)); got != 42 {
		t.Errorf("a value: %d", got)
	}
}

func TestAZeroValueIsLeftOut(t *testing.T) {
	if got := maybe.Of(""); got != nil {
		t.Errorf("zero: %v", *got)
	}
	if got := maybe.Of("a"); got == nil || *got != "a" {
		t.Errorf("a value: %v", got)
	}
}
