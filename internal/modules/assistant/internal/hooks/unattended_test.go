// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package hooks

import (
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// A tool may run where nobody waits (a workflow's step) only under an
// active target rule marked "also unattended" that names it: the
// organization's, or a person's while the organization allows such rules,
// and not once it ended.
func TestOnlyAMarkedTargetRuleLetsAToolRunUnattended(t *testing.T) {
	now := time.Now()
	marked := func(scope Scope) Hook {
		h := trust(scope, "send", runs.LevelTarget)
		h.Tools, h.Targets, h.Trust.Unattended = []string{"my_mail_send"}, []string{"mail:ann@example.com"}, true
		return h
	}
	ended := marked(ScopeOrganization)
	ended.Trust.ExpiresAt = new(now.Add(-time.Minute))
	audited := marked(ScopeOrganization)
	audited.Mode = ModeAudit
	unmarked := marked(ScopeOrganization)
	unmarked.Trust.Unattended = false
	tool := trust(ScopeOrganization, "tool", runs.LevelTool)
	tool.Tools, tool.Trust.Unattended = []string{"my_mail_send"}, true
	allows, forbids := Policy{Unattended: true}, Policy{}
	for name, c := range map[string]struct {
		hook   Hook
		policy Policy
		want   bool
	}{
		"the organization's":                {marked(ScopeOrganization), forbids, true},
		"a person's, allowed":               {marked(ScopePerson), allows, true},
		"a person's, not allowed":           {marked(ScopePerson), forbids, false},
		"an assistant's":                    {marked(ScopeAssistant), allows, false},
		"not marked":                        {unmarked, allows, false},
		"a rule for the tool, not a target": {tool, allows, false},
		"ended":                             {ended, allows, false},
		"in audit mode":                     {audited, allows, false},
	} {
		chain := NewChain([]Hook{c.hook}).Under(c.policy, now)
		if got := chain.Unattended("my_mail_send"); got != c.want {
			t.Errorf("%s: %v; want %v", name, got, c.want)
		}
		if chain.Unattended("my_mail_delete") {
			t.Errorf("%s: a tool the rule does not name", name)
		}
	}
}
