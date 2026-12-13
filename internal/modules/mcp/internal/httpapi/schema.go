// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

const componentRef = "#/components/schemas/"

// inputSchema builds the tool's input schema from its parameters (the
// path's and the operation's) and the operation's body. The contract's components it refers to go into
// "$defs", so the schema stands alone.
func inputSchema(spec *openapi3.T, op *openapi3.Operation, params openapi3.Parameters, t *Tool) ([]byte, error) {
	props := map[string]any{}
	var required []string
	for _, ref := range params {
		p := ref.Value
		if p.In != openapi3.ParameterInPath && p.In != openapi3.ParameterInQuery {
			// An optional header (If-None-Match) only saves a transfer.
			if p.Required {
				return nil, fmt.Errorf("parameter %s: %s parameters are not offered as tools", p.Name, p.In)
			}
			continue
		}
		schema, err := plain(p.Schema)
		if err != nil {
			return nil, err
		}
		if p.Description != "" {
			schema["description"] = p.Description
		}
		props[p.Name] = schema
		if p.Required {
			required = append(required, p.Name)
		}
		t.params = append(t.params, param{name: p.Name, in: p.In, array: p.Schema.Value != nil && p.Schema.Value.Type.Is(openapi3.TypeArray)})
	}
	if err := bodySchema(op, t, props, &required); err != nil {
		return nil, err
	}
	schema := map[string]any{"type": "object", "additionalProperties": false, "properties": props}
	if len(required) > 0 {
		schema["required"] = required
	}
	defs, err := definitions(spec, schema)
	if err != nil {
		return nil, err
	}
	if len(defs) > 0 {
		schema["$defs"] = defs
	}
	return json.Marshal(schema, json.Deterministic(true))
}

// bodySchema adds "body" for a JSON request body and "content" for a
// file's bytes.
func bodySchema(op *openapi3.Operation, t *Tool, props map[string]any, required *[]string) error {
	if op.RequestBody == nil {
		return nil
	}
	rb := op.RequestBody.Value
	name := "body"
	if media := rb.Content.Get("application/json"); media != nil {
		schema, err := plain(media.Schema)
		if err != nil {
			return err
		}
		props[name] = schema
		t.body = true
	} else if rb.Content.Get("application/octet-stream") != nil {
		name = "content"
		props[name] = map[string]any{
			"type":            "string",
			"contentEncoding": "base64",
			"description":     "The file's bytes in base64.",
		}
		t.binary = true
	} else {
		return fmt.Errorf("request body: only JSON and raw bytes are offered as tools")
	}
	if rb.Required {
		*required = append(*required, name)
	}
	return nil
}

// plain is a contract schema as generic JSON.
func plain(ref *openapi3.SchemaRef) (map[string]any, error) {
	raw, err := json.Marshal(ref)
	if err != nil {
		return nil, fmt.Errorf("schema: %w", err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("schema: %w", err)
	}
	return out, nil
}

// definitions rewrites every reference to a component into "$defs" and
// returns the components the schema needs, transitively.
func definitions(spec *openapi3.T, schema map[string]any) (map[string]any, error) {
	defs := map[string]any{}
	queue := rewriteRefs(schema, nil)
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		if _, done := defs[name]; done {
			continue
		}
		ref, ok := spec.Components.Schemas[name]
		if !ok {
			return nil, fmt.Errorf("unknown schema %s", name)
		}
		def, err := plain(ref)
		if err != nil {
			return nil, err
		}
		defs[name] = def
		queue = rewriteRefs(def, queue)
	}
	return defs, nil
}

// rewriteRefs points the references in v at "$defs" and appends the
// components they name to names.
func rewriteRefs(v any, names []string) []string {
	switch v := v.(type) {
	case map[string]any:
		if ref, ok := v["$ref"].(string); ok {
			if name, ok := strings.CutPrefix(ref, componentRef); ok {
				v["$ref"] = "#/$defs/" + name
				if !slices.Contains(names, name) {
					names = append(names, name)
				}
			}
		}
		for _, child := range v {
			names = rewriteRefs(child, names)
		}
	case []any:
		for _, child := range v {
			names = rewriteRefs(child, names)
		}
	}
	return names
}
