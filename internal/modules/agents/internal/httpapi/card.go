// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/http"
	"os"
)

// card is an assistant's agent card (A2A 1.0): its name, the JSON-RPC
// interface, that it takes an API key as a bearer token, and one skill,
// conversing. It names no instructions or model, only what the directory
// shows every member. The card takes the key too: a name is the
// workspace's, not the public's.
func (s *server) card(w http.ResponseWriter, r *http.Request) {
	a, err := s.ops.assistant(r.Context(), r.PathValue("assistantId"))
	if err != nil {
		status := http.StatusInternalServerError
		if ref, ok := errors.AsType[*refusal](err); ok {
			status = ref.status
		}
		http.Error(w, http.StatusText(status), status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.MarshalWrite(w, Card(a.DisplayName, s.public+basePath+"/a2a/assistants/"+a.Id.String())) // the client went away
}

// Card is the agent card of the assistant called name, whose JSON-RPC
// interface is at endpoint.
func Card(name, endpoint string) map[string]any {
	return map[string]any{
		"name": name,
		"description": "An assistant of this Aiyori workspace. " +
			"It answers in a conversation of the workspace as the API key's account: a channel or thread the key reaches" +
			" (contextId channel:<id> or thread:<channel>:<message>), else the account's direct conversation with it.",
		"version": "1",
		"supportedInterfaces": []map[string]any{
			{"url": endpoint, "protocolBinding": "JSONRPC", "protocolVersion": A2AVersion},
		},
		"capabilities": map[string]any{"streaming": false, "pushNotifications": false, "extendedAgentCard": false},
		"securitySchemes": map[string]any{"aiyoriApiKey": map[string]any{"httpAuthSecurityScheme": map[string]any{
			"scheme": "Bearer", "description": "An Aiyori API key: the assistant acts with its scopes and channels.",
		}}},
		"securityRequirements": []map[string]any{{"schemes": map[string]any{"aiyoriApiKey": map[string]any{"list": []string{}}}}},
		"defaultInputModes":    []string{"text/plain", "application/json"},
		"defaultOutputModes":   []string{"text/markdown"},
		"skills": []map[string]any{{
			"id": "converse", "name": "Converse", "tags": []string{"chat"},
			"description": "Answers a message in a conversation of the workspace, with what the conversation, its skills and connectors give it.",
		}},
	}
}

// WriteCardSurface writes an assistant's card, as a client of another
// release reads it, to path: the snapshot `make api-breaking` compares
// with the last release's (ADR 0033, internal/changelog Surface).
func WriteCardSurface(path string) error {
	raw, err := json.Marshal(Card("An assistant", "https://aiyori.example"+basePath+"/a2a/assistants/{assistantId}"),
		jsontext.WithIndent("  "), json.Deterministic(true))
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o644) //nolint:gosec // a file of the repository
}
