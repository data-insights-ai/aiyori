// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package refusals_test

import (
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/refusals"
)

// A refusal of the right is identity's, so the API answers it as every
// other forbidden call; the others are the module's own and apart.
func TestTheRefusalsAreApart(t *testing.T) {
	if !errors.Is(refusals.ErrForbidden, identity.ErrForbidden) {
		t.Error("ErrForbidden is not identity's")
	}
	all := []error{refusals.ErrNotFound, refusals.ErrForbidden, refusals.ErrInvalidInput, refusals.ErrConflict}
	for i, a := range all {
		for j, b := range all {
			if i != j && errors.Is(a, b) {
				t.Errorf("%v is %v", a, b)
			}
		}
	}
}
