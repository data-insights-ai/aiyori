// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package imports_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/emoji"
	"github.com/data-insights-ai/aiyori/internal/modules/imports"
)

// An emoji beyond the workspace's cap is a skipped line, and the run
// goes on; it does not fail the import.
func TestAnEmojiBeyondTheCapIsSkipped(t *testing.T) {
	h := newHarness(t, imports.DefaultSettings, func(p *emoji.Ports) { p.Max = 1 })
	lines := []string{
		`{"type":"version","version":1}`,
		`{"type":"team","team":{"name":"acme","display_name":"Acme","type":"O"}}`,
		`{"type":"emoji","emoji":{"name":"first","image":"emoji/e1/image"}}`,
		`{"type":"emoji","emoji":{"name":"second","image":"emoji/e2/image"}}`,
	}
	image := imageOf(t, 32, 32, "gif")
	archive := zipOf(t, [2]string{"export.jsonl", strings.Join(lines, "\n") + "\n"},
		[2]string{"data/emoji/e1/image", image}, [2]string{"data/emoji/e2/image", image})
	r := h.run(archive, "acme")
	if r.State != imports.StateDone || r.Counts.Emoji != 1 || !slices.Equal(r.Problems, []imports.Problem{{Line: 4, Reason: imports.SkipInvalid}}) {
		t.Fatalf("the run: %s %+v %v", r.State, r.Counts, r.Problems)
	}
}
