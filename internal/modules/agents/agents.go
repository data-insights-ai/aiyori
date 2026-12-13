// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package agents is the module that lets outside agents and apps reach
// Aiyori's assistants (docs/adr/0018-feature-modules.md): an A2A 1.0
// server (JSON-RPC binding, a card per assistant) for agents, and an AG-UI
// endpoint for apps that embed an assistant (CopilotKit, for one). Neither
// holds state or permissions of its own: like the mcp module, each step is
// an operation's own HTTP request to the API with the caller's context, so
// an API key's scopes, its channels, the limits and the audit decide as
// over HTTP. The endpoints are in internal/httpapi; this package holds
// the module's name.
package agents

//go:generate go run ../../../cmd/aiyori a2a-surface ../../../api/surface/a2a-card.json

// ModuleName is the module's name: its fragment api/modules/agents.yaml,
// which lists the endpoints (x-endpoints).
const ModuleName = "agents"
