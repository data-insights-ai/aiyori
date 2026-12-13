// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package changelog

import (
	"encoding/json/v2"
	"testing"
)

// The surface beyond REST becomes operations oasdiff judges by its rules
// for a client: what Aiyori sends (a webhook's payload, an MCP tool's
// output, the agent card) is an answer, so a removed field breaks; what
// a client sends (a tool's input, a webhook's reply) is a request, so a
// field made required breaks; a removed tool or skill is a removed path.
func TestSurfaceIsWhatAClientReadsAndSends(t *testing.T) {
	files := map[string][]byte{
		contractFile: []byte("openapi: 3.1.0\nwebhooks:\n  posted:\n    post:\n      operationId: receivePosted\n" +
			"      requestBody: {content: {application/json: {schema: {$ref: \"#/components/schemas/Payload\"}}}}\n" +
			"      responses: {\"200\": {description: reply, content: {application/json: {schema: {$ref: \"#/components/schemas/Reply\"}}}}}\n" +
			"components:\n  schemas:\n    Payload: {type: object}\n    Reply: {type: object}\n"),
		mcpToolsFile: []byte(`[{"name":"send","inputSchema":{"type":"object","properties":{"to":{"$ref":"#/$defs/Target"}},"$defs":{"Target":{"type":"string"}}},` +
			`"outputSchema":{"type":"object","properties":{"id":{"type":"string"}}}}]`),
		a2aCardFile: []byte(`{"name":"A","skills":[{"id":"converse","name":"Converse"}]}`),
	}
	raw, err := Surface(files)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths      map[string]map[string]map[string]any `json:"paths"`
		Components struct {
			Schemas map[string]any `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	sent, _ := json.Marshal(doc.Paths["/outgoing/posted"]["post"], json.Deterministic(true))
	if string(sent) != `{"operationId":"outgoing_posted","requestBody":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/Reply"}}}},`+
		`"responses":{"200":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/Payload"}}},"description":"sent"}}}` {
		t.Errorf("the webhook: %s", sent)
	}
	tool, _ := json.Marshal(doc.Paths["/mcp/tools/send"]["post"]["requestBody"], json.Deterministic(true))
	want := `{"content":{"application/json":{"schema":{"properties":{"to":{"$ref":"#/components/schemas/mcp_send_Target"}},"type":"object"}}},` +
		`"required":true}`
	if _, ok := doc.Components.Schemas["mcp_send_Target"]; !ok || string(tool) != want {
		t.Errorf("the tool's input: %s", tool)
	}
	if doc.Paths["/a2a/skills/converse"] == nil || doc.Paths["/a2a/agent-card"] == nil {
		t.Errorf("the card: %v", doc.Paths)
	}
}
