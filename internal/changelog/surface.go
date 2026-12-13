// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package changelog

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// The files the public surface beyond REST is read from (ADR 0033): the
// contract, whose webhooks are the payloads Aiyori sends and whose
// x-endpoints are the routes outside the REST API (MCP, A2A, signed
// webhooks, federation), and the snapshots `make generate` writes from
// the code of what no contract describes.
const (
	contractFile = "api/openapi.yaml"
	mcpToolsFile = "api/surface/mcp-tools.json"
	a2aCardFile  = "api/surface/a2a-card.json"
)

// federation is the module whose endpoints both sides of a share call, so
// a peer of another release both sends and receives each body.
const federation = "shares"

// SurfaceFiles reads the files of the surface at rev, or in dir when rev
// is ""; a file rev does not have yet is left out.
func (r Repository) SurfaceFiles(ctx context.Context, rev string) (map[string][]byte, error) {
	out := map[string][]byte{}
	for _, name := range []string{contractFile, mcpToolsFile, a2aCardFile} {
		if rev == "" {
			raw, err := os.ReadFile(filepath.Join(r.Dir, name)) // #nosec G304 -- a fixed file of the repository
			if err == nil {
				out[name] = raw
			} else if !os.IsNotExist(err) {
				return nil, err
			}
			continue
		}
		if _, err := r.git(ctx, "cat-file", "-e", rev+":"+name); err != nil {
			continue // the release before the file existed
		}
		raw, err := r.git(ctx, "show", rev+":"+name)
		if err != nil {
			return nil, err
		}
		out[name] = []byte(raw)
	}
	return out, nil
}

// Surface is the public surface beyond REST as one OpenAPI document, so
// oasdiff compares it with the last release's as it compares the REST
// contract, with its rules for what breaks a client (a removed tool or
// field, a field made required):
//
//   - /mcp/tools/{tool}: an MCP tool's input as the request, its output as
//     the answer;
//   - /outgoing/{webhook}: what Aiyori sends an outgoing webhook or slash
//     command as the answer, as a client reads it, and the reply it reads
//     as the request;
//   - /endpoints/{module}{path}: a route outside the REST API as the
//     contract lists it (x-endpoints), and /federation-sent{path} the
//     federation's routes the other way round, as Aiyori calls a peer;
//   - /a2a/agent-card and /a2a/skills/{id}: the agent card, every field
//     a client may read, and each skill.
func Surface(files map[string][]byte) ([]byte, error) {
	var contract map[string]any
	if err := yaml.Unmarshal(files[contractFile], &contract); err != nil {
		return nil, fmt.Errorf("%s: %w", contractFile, err)
	}
	components, _ := contract["components"].(map[string]any)
	if components == nil {
		components = map[string]any{}
	}
	schemas, _ := components["schemas"].(map[string]any)
	if schemas == nil {
		schemas = map[string]any{}
		components["schemas"] = schemas
	}
	paths := map[string]any{}
	webhooks, _ := contract["webhooks"].(map[string]any)
	for name, item := range webhooks {
		for method, op := range operations(item) {
			paths["/outgoing/"+name] = map[string]any{method: reversed(op, "outgoing_"+name)}
		}
	}
	endpoints, _ := contract["x-endpoints"].(map[string]any)
	for module, routes := range endpoints {
		routes, _ := routes.(map[string]any)
		for path, item := range routes {
			paths["/endpoints/"+module+path] = item
			if module != federation {
				continue
			}
			sent := map[string]any{}
			for method, op := range operations(item) {
				sent[method] = reversed(op, "sent_"+fmt.Sprint(op["operationId"]))
			}
			paths["/federation-sent"+path] = sent
		}
	}
	if err := mcpTools(files[mcpToolsFile], paths, schemas); err != nil {
		return nil, err
	}
	if err := agentCard(files[a2aCardFile], paths); err != nil {
		return nil, err
	}
	doc := map[string]any{
		"openapi":    contract["openapi"],
		"info":       map[string]any{"title": "Aiyori's public surface beyond REST", "version": "surface"},
		"paths":      paths,
		"components": components,
	}
	return json.Marshal(doc, jsontext.WithIndent("  "), json.Deterministic(true))
}

// operations are the operations of a path item, by method.
func operations(item any) map[string]map[string]any {
	out := map[string]map[string]any{}
	m, _ := item.(map[string]any)
	for method, op := range m {
		if op, ok := op.(map[string]any); ok && slices.Contains([]string{"get", "put", "post", "delete", "patch"}, method) {
			out[method] = op
		}
	}
	return out
}

// reversed is op seen from the other side: what it sends (its request
// body) is the answer the other side reads, and its first success
// answer's body is the request the other side sends.
func reversed(op map[string]any, id string) map[string]any {
	out := map[string]any{"operationId": id, "responses": map[string]any{"200": map[string]any{"description": "sent"}}}
	if body, ok := op["requestBody"].(map[string]any); ok {
		out["responses"] = map[string]any{"200": map[string]any{"description": "sent", "content": body["content"]}}
	}
	responses, _ := op["responses"].(map[string]any)
	for _, status := range slices.Sorted(maps.Keys(responses)) {
		answer, _ := responses[status].(map[string]any)
		if content, ok := answer["content"]; ok && strings.HasPrefix(status, "2") {
			out["requestBody"] = map[string]any{"content": content}
			break
		}
	}
	return out
}

// mcpTool is a tool of the MCP snapshot (mcpdocs.WriteSurface).
type mcpTool struct {
	Name         string         `json:"name"`
	InputSchema  map[string]any `json:"inputSchema"`
	OutputSchema map[string]any `json:"outputSchema,omitempty"`
}

// mcpTools adds each tool of the snapshot, its schemas' $defs moved into
// the document's components under the tool's name.
func mcpTools(raw []byte, paths, schemas map[string]any) error {
	if raw == nil {
		return nil
	}
	var tools []mcpTool
	if err := json.Unmarshal(raw, &tools); err != nil {
		return fmt.Errorf("%s: %w", mcpToolsFile, err)
	}
	for _, t := range tools {
		op := map[string]any{
			"operationId": "mcp_" + t.Name,
			"requestBody": map[string]any{"required": true, "content": jsonContent(hoist(t.InputSchema, t.Name, schemas))},
			"responses":   map[string]any{"200": map[string]any{"description": "the tool's result"}},
		}
		if t.OutputSchema != nil {
			op["responses"] = map[string]any{"200": map[string]any{"description": "the tool's result", "content": jsonContent(hoist(t.OutputSchema, t.Name, schemas))}}
		}
		paths["/mcp/tools/"+t.Name] = map[string]any{"post": op}
	}
	return nil
}

func jsonContent(schema any) map[string]any {
	return map[string]any{"application/json": map[string]any{"schema": schema}}
}

// hoist moves a standalone JSON Schema's $defs into schemas as
// mcp_<tool>_<name> and points its references there.
func hoist(schema map[string]any, tool string, schemas map[string]any) map[string]any {
	prefix := "mcp_" + tool + "_"
	defs, _ := schema["$defs"].(map[string]any)
	delete(schema, "$defs")
	delete(schema, "$schema")
	for name, def := range defs {
		schemas[prefix+name] = rewriteRefs(def, prefix)
	}
	out, _ := rewriteRefs(schema, prefix).(map[string]any)
	return out
}

func rewriteRefs(v any, prefix string) any {
	switch v := v.(type) {
	case map[string]any:
		for k, sub := range v {
			if s, ok := sub.(string); ok && k == "$ref" && strings.HasPrefix(s, "#/$defs/") {
				v[k] = "#/components/schemas/" + prefix + strings.TrimPrefix(s, "#/$defs/")
				continue
			}
			v[k] = rewriteRefs(sub, prefix)
		}
	case []any:
		for i, sub := range v {
			v[i] = rewriteRefs(sub, prefix)
		}
	}
	return v
}

// agentCard adds the card as a schema of every field it has, each
// required, and each skill under its id.
func agentCard(raw []byte, paths map[string]any) error {
	if raw == nil {
		return nil
	}
	var card map[string]any
	if err := json.Unmarshal(raw, &card); err != nil {
		return fmt.Errorf("%s: %w", a2aCardFile, err)
	}
	skills, _ := card["skills"].([]any)
	for _, s := range skills {
		skill, _ := s.(map[string]any)
		paths["/a2a/skills/"+fmt.Sprint(skill["id"])] = map[string]any{"get": map[string]any{
			"operationId": "a2a_skill_" + fmt.Sprint(skill["id"]),
			"responses":   map[string]any{"200": map[string]any{"description": "the skill", "content": jsonContent(schemaOf(skill))}},
		}}
	}
	paths["/a2a/agent-card"] = map[string]any{"get": map[string]any{
		"operationId": "a2a_agent_card",
		"responses":   map[string]any{"200": map[string]any{"description": "the card", "content": jsonContent(schemaOf(card))}},
	}}
	return nil
}

// schemaOf is the schema of a JSON value as a client relies on it: an
// object with each of its fields required, an array of its first item.
func schemaOf(v any) map[string]any {
	switch v := v.(type) {
	case map[string]any:
		props := map[string]any{}
		for k, sub := range v {
			props[k] = schemaOf(sub)
		}
		return map[string]any{"type": "object", "required": slices.Sorted(maps.Keys(v)), "properties": props}
	case []any:
		if len(v) == 0 {
			return map[string]any{"type": "array"}
		}
		return map[string]any{"type": "array", "items": schemaOf(v[0])}
	case string:
		return map[string]any{"type": "string"}
	case bool:
		return map[string]any{"type": "boolean"}
	case float64:
		return map[string]any{"type": "number"}
	}
	return map[string]any{}
}

// Unsnapshotted are the snapshots (api/surface/) files lacks: a release
// before a snapshot was committed has none, and it cannot be generated
// at that release's tag (the roles that write it came later), so what
// it covers is compared only from the first release that has it.
func Unsnapshotted(files map[string][]byte) []string {
	var out []string
	for _, name := range []string{mcpToolsFile, a2aCardFile} {
		if _, ok := files[name]; !ok {
			out = append(out, name)
		}
	}
	return out
}
