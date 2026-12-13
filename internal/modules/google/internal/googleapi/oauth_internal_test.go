// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package googleapi

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// The accesses a person may grant (google.Accesses, Google's catalog
// entry) and those that ask Google for scopes are the same: none is
// offered that grants nothing, none asks for scopes nobody is offered.
func TestEveryAccessOfferedAsksForItsScopes(t *testing.T) {
	for _, a := range google.Accesses {
		if len(scopesOf[a]) == 0 {
			t.Errorf("%s asks Google for no scope", a)
		}
	}
	if len(scopesOf) != len(google.Accesses) {
		t.Errorf("%d accesses have scopes, %d are offered", len(scopesOf), len(google.Accesses))
	}
}
