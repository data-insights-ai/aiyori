// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"slices"
	"strings"
)

// Gate is a chain's active request rules on one tool as data: a browser
// applies them to every request of its pages in its sandbox (browse.mjs
// mirrors Admits), where a redirect or a link leads to hosts its call did
// not name.
type Gate struct {
	// DenyAll says a rule denies every call of the tool: an allow rule
	// that leaves it out.
	DenyAll bool       `json:"denyAll"`
	Rules   []GateRule `json:"rules"`
}

// GateRule is one rule: allow (the call must match it), deny, or confirm,
// which nobody can confirm during a run and so denies there; Tool says
// whether its tools match the tool. Targets empty matches every target, a
// pattern ending in * every one that starts with the rest.
type GateRule struct {
	Action  string   `json:"action"`
	Tool    bool     `json:"tool"`
	Targets []string `json:"targets"`
}

// Admits reports whether a call with targets passes every rule, as the
// chain's request phase would without the person's confirmation.
func (g Gate) Admits(targets []string) bool {
	if g.DenyAll {
		return false
	}
	for _, r := range g.Rules {
		applies := r.Tool && (len(r.Targets) == 0 || slices.ContainsFunc(targets, func(t string) bool {
			return slices.ContainsFunc(r.Targets, func(p string) bool {
				prefix, wild := strings.CutSuffix(p, "*")
				return p == t || wild && strings.HasPrefix(t, prefix)
			})
		}))
		if applies != (r.Action == "allow") {
			return false
		}
	}
	return true
}
