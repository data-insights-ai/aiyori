// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package sandbox_test

import (
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
)

// The driver gets only the rules that can decide a browser request: one
// for other tools or other targets goes, and an allow of that kind,
// which no browser call meets, denies every request.
func TestTheDriverGetsOnlyTheBrowsersRules(t *testing.T) {
	deny := runs.GateRule{Action: "deny", Tool: true, Targets: []string{"browser/.evil.example"}}
	g := sandbox.BrowserGate(runs.Gate{Rules: []runs.GateRule{
		deny,
		{Action: "deny", Tool: false, Targets: []string{"browser/docs.example"}},
		{Action: "confirm", Tool: true, Targets: []string{"messages/*"}},
		{Action: "deny", Tool: true, Targets: []string{"b*"}},
	}})
	if g.DenyAll || len(g.Rules) != 2 || !slices.Equal(g.Rules[0].Targets, deny.Targets) || g.Rules[1].Targets[0] != "b*" {
		t.Errorf("gate %+v", g)
	}
	for _, other := range []runs.GateRule{{Action: "allow", Tool: false}, {Action: "allow", Tool: true, Targets: []string{"messages/*"}}} {
		if g := sandbox.BrowserGate(runs.Gate{Rules: []runs.GateRule{deny, other}}); !g.DenyAll || len(g.Rules) != 0 || g.Admits([]string{"browser"}) {
			t.Errorf("%+v: gate %+v", other, g)
		}
	}
}
