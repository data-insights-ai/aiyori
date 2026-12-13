// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package hooks

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// A gate decides as the chain's request phase does without the person:
// what a browser's proxy admits in its sandbox is what the chain would.
func TestAGateDecidesAsTheChain(t *testing.T) {
	rule := func(action Action, mode Mode, tools []string, targets ...string) Hook {
		h := hook(ScopeOrganization, string(action), action, 0)
		h.Mode, h.Tools, h.Targets = mode, tools, targets
		return h
	}
	browser := []string{"use_browser"}
	chains := map[string][]Hook{
		"none":           nil,
		"deny a host":    {rule(ActionDeny, ModeActive, browser, "browser/evil.example")},
		"deny a prefix":  {rule(ActionDeny, ModeActive, nil, "browser/10.*")},
		"allow some":     {rule(ActionAllow, ModeActive, browser, "browser/docs.example", "browser/wiki.example")},
		"allow another":  {rule(ActionAllow, ModeActive, []string{"read_thread"}, "messages/*")},
		"confirm a host": {rule(ActionConfirm, ModeActive, browser, "browser/shop.example")},
		"audit only":     {rule(ActionDeny, ModeAudit, browser, "browser/evil.example")},
		"redact":         {rule(ActionRedact, ModeActive, browser, "browser/evil.example")},
	}
	hosts := []string{"evil.example", "docs.example", "shop.example", "10.0.0.1", "other.example"}
	for name, hs := range chains {
		c := NewChain(hs)
		g := c.Gate("use_browser")
		for _, host := range hosts {
			targets := []string{"browser", "browser/" + host}
			want := c.Request(runs.HookCall{Tool: "use_browser", Targets: targets, Writes: true}).Outcome == runs.OutcomePass
			if got := g.Admits(targets); got != want {
				t.Errorf("%s, %s: gate %v, chain %v", name, host, got, want)
			}
		}
	}
}
