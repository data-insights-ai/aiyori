// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package api

// storedAgent is how the modules and their tables name an agent's scope:
// the database keeps "assistant" (ADR 0040), the API says "agent".
const storedAgent = "assistant"

// Stored is the scope as the modules store it.
func (s AgentScope) Stored() string {
	if s == AgentScopeAgent {
		return storedAgent
	}
	return string(s)
}

// AgentScopeOf is a stored scope as the API names it.
func AgentScopeOf[S ~string](stored S) AgentScope {
	if string(stored) == storedAgent {
		return AgentScopeAgent
	}
	return AgentScope(stored)
}
