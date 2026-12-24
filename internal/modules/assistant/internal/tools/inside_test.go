// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/foreign"
)

// A call carries every message by its id alone, for the api to read, and of
// the other texts the newest that fit.
func TestACallCarriesItsRunsMaterialWithinBounds(t *testing.T) {
	message := func() foreign.Material {
		return foreign.Material{Origin: foreign.Origin{Kind: foreign.OriginMessage, ID: uuid.NewV7().String()}, Text: "a copy"}
	}
	result := func(text string) foreign.Material {
		return foreign.Material{Origin: foreign.Origin{Kind: foreign.OriginToolResult}, Text: text}
	}
	large := strings.Repeat("x", maxCarried-1)
	first, last := message(), message()
	got := carried([]foreign.Material{first, result("too much by now"), last, result(large), result("n")})
	first.Text, last.Text = "", ""
	if want := []foreign.Material{result("n"), result(large), last, first}; len(got) != len(want) || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] || got[3] != want[3] {
		t.Errorf("carried %d texts", len(got))
	}
}
