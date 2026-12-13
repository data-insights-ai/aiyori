// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package hooks

import (
	"slices"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// A command with internet sends out what no destination shows: a rule
// for the tool or every outbound tool lifts it only past the judge, even
// before any tool result, and the organization can keep the sandbox's
// network asking for everyone.
func TestACommandWithInternetAlwaysGoesToTheJudge(t *testing.T) {
	run := runs.HookCall{Tool: "run", Asks: true, Outbound: true, Opaque: true, Group: runs.GroupSandbox}
	tool := trust(ScopePerson, "run", runs.LevelTool)
	tool.Tools = []string{"run"}
	for name, h := range map[string]Hook{"tool": tool, "all": trust(ScopePerson, "all", runs.LevelAll)} {
		v := NewChain([]Hook{h}).Request(run)
		if v.Outcome != runs.OutcomePass || v.Trust == nil || !v.Trust.Judge {
			t.Errorf("%s: %+v", name, v)
		}
	}
	capped := DefaultPolicy()
	capped.MaxLevels = map[string]runs.Level{runs.GroupSandbox: runs.LevelAsk}
	c := NewChain([]Hook{tool}).Under(capped, time.Now())
	if v := c.Request(run); v.Outcome != runs.OutcomeConfirm || len(v.Ask.Levels) != 0 {
		t.Errorf("the sandbox kept at ask: %+v", v)
	}
}

// A rule for a host vouches for the host, not for what its URL carries:
// after a tool result a URL with a path or a query goes to the judge; a
// bare host, or an answer that read nothing, does not.
func TestATargetRuleJudgesAURLThatCarriesData(t *testing.T) {
	site := trust(ScopePerson, "site", runs.LevelTarget)
	site.Tools, site.Targets = []string{"web_fetch"}, []string{"host:example.com"}
	call := func(tainted, payload bool) runs.HookCall {
		d := runs.Destination{Kind: runs.DestinationHost, Value: "example.com"}
		return runs.HookCall{Tool: "web_fetch", Asks: true, Outbound: true, Tainted: tainted, Payload: payload,
			Group: runs.GroupWeb, Destinations: []runs.Destination{d}, Targets: []string{d.Target()}}
	}
	for _, tc := range []struct {
		tainted, payload, judge bool
	}{{true, true, true}, {true, false, false}, {false, true, false}} {
		v := NewChain([]Hook{site}).Request(call(tc.tainted, tc.payload))
		if v.Outcome != runs.OutcomePass || v.Trust == nil || v.Trust.Judge != tc.judge {
			t.Errorf("tainted %v, payload %v: %+v", tc.tainted, tc.payload, v)
		}
	}
}

// Text typed into a page may leave through its form to any host: no rule
// for the page's host lifts it, the card offers no such rule, and under a
// broad rule it goes to the judge once the answer read a tool result.
func TestTypingIntoAPageIsNoTargetsToAllow(t *testing.T) {
	host := runs.Destination{Kind: runs.DestinationHost, Value: "shop.example"}
	form := runs.Destination{Kind: runs.DestinationForm, Value: "shop.example"}
	call := runs.HookCall{Tool: "use_browser", Asks: true, Outbound: true, Tainted: true, Group: runs.GroupBrowser,
		Destinations: []runs.Destination{host, form}, Targets: []string{host.Target(), form.Target()}}
	site := trust(ScopePerson, "shop", runs.LevelTarget)
	site.Tools, site.Targets = []string{"use_browser"}, []string{"host:shop.example"}
	c := NewChain([]Hook{site})
	if v := c.Request(call); v.Outcome != runs.OutcomeConfirm || slices.Contains(v.Ask.Levels, runs.LevelTarget) {
		t.Errorf("a rule for the host lifted typing: %+v", v)
	}
	tool := trust(ScopePerson, "browser", runs.LevelTool)
	tool.Tools = []string{"use_browser"}
	if v := NewChain([]Hook{tool}).Request(call); v.Trust == nil || !v.Trust.Judge {
		t.Errorf("under a rule for the tool: %+v", v)
	}
}
