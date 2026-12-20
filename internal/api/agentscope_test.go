// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package api

import "testing"

func TestAgentScopeIsStoredAsAssistant(t *testing.T) {
	for _, s := range []AgentScope{AgentScopeOrganization, AgentScopeChannel, AgentScopePerson, AgentScopeAgent} {
		stored := s.Stored()
		back := AgentScopeOf(stored)
		if back != s {
			t.Errorf("%s stored as %q reads back as %s", s, stored, back)
		}
	}
	got := AgentScopeAgent.Stored()
	if got != "assistant" {
		t.Errorf("an agent's scope is stored as %q", got)
	}
}
