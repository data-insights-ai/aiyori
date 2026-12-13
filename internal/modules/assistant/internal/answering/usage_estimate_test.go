// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answering

import (
	"reflect"
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// A stopped call whose provider named only the model is settled at the
// estimate, under that model, with the tools it used; reported tokens or
// a cost are kept.
func TestAStoppedCallIsNeverSettledAtNothing(t *testing.T) {
	est := runs.Usage{Model: "estimated", InputTokens: 40, OutputTokens: 3, CostUSD: 0.01}
	got := (runs.Usage{Model: "reported", Tools: []string{"react"}}).OrEstimate(est)
	if got.InputTokens != 40 || got.CostUSD != 0.01 || got.Model != "reported" || !slices.Equal(got.Tools, []string{"react"}) {
		t.Errorf("only a model reported: %+v", got)
	}
	if got := (runs.Usage{}).OrEstimate(est); !reflect.DeepEqual(got, est) {
		t.Errorf("nothing reported: %+v", got)
	}
	reported := runs.Usage{Model: "reported", InputTokens: 12}
	if got := reported.OrEstimate(est); !reflect.DeepEqual(got, reported) {
		t.Errorf("tokens reported: %+v", got)
	}
}

// The tools and skills of a run's calls add up, each named once.
func TestARunNamesEachToolAndSkillOnce(t *testing.T) {
	u := runs.Usage{Tools: []string{"read_thread"}, Skills: []string{"brand"}}.
		Plus(runs.Usage{Tools: []string{"read_thread", "read_skill"}, Skills: []string{"brand", "legal"}, InputTokens: 3})
	if !slices.Equal(u.Tools, []string{"read_thread", "read_skill"}) || !slices.Equal(u.Skills, []string{"brand", "legal"}) || u.InputTokens != 3 {
		t.Errorf("usage %+v", u)
	}
}
