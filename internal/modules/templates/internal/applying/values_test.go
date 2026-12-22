// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
)

// The applied row never keeps an addresses parameter's addresses (docs/explanation/templates.md, "Applied templates"): only invitations' ids, which the channel
// part will add; the other values stay as given.
func TestTheStoredValuesHoldNoAddresses(t *testing.T) {
	def := definition.Definition{Parameters: []definition.Parameter{
		{Name: "channel", Type: definition.TypeChannel},
		{Name: "guests", Type: definition.TypeAddresses},
	}}
	given := map[string]any{"channel": "c1", "guests": []any{"eve@example.org"}}
	got := storedValues(def, given)
	if len(got) != 1 || got["channel"] != "c1" {
		t.Errorf("stored %v", got)
	}
	if _, ok := given["guests"]; !ok {
		t.Error("the request's values changed")
	}
}
