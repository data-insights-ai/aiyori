// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// offersAll is a chain that offers every tool.
type offersAll struct{ runs.Chain }

func (offersAll) Offers(string) bool { return true }

// The tools lead the cached prefix, so they are offered in one order
// whatever order they were added in: the built-in ones first, then the
// connectors' by name.
func TestToolsAreOfferedInAStableOrder(t *testing.T) {
	names := []string{"zeta__find", ProposeTool, "alpha__list", "react", "read_thread", readSkillTool}
	var want []string
	for i := range 20 {
		tools := map[string]Tool{}
		for _, n := range slices.Concat(names[i%len(names):], names[:i%len(names)]) {
			tools[n] = Tool{Spec: runs.ToolSpec{Name: n}}
		}
		var got []string
		for _, s := range Offered(offersAll{}, "", tools, false) {
			got = append(got, s.Name)
		}
		if want == nil {
			want = got
		}
		if !slices.Equal(got, want) {
			t.Fatalf("order %v, then %v", want, got)
		}
	}
	if !slices.Equal(want, []string{"read_thread", "react", ProposeTool, readSkillTool, "alpha__list", "zeta__find"}) {
		t.Errorf("order %v", want)
	}
}
