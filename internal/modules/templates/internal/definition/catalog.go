// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

import "github.com/data-insights-ai/aiyori/internal/modules/workflows"

// Catalog is the workflow catalog's field types, by kind and field: which
// fields of a workflow part take a parameter, of which type, and which
// only as text. It is read from the catalog's JSON Schema
// (listWorkflowKinds), so a new kind or field needs nothing here.
type Catalog struct {
	triggers, steps map[string]map[string]field
}

// field is a field's type (x-field-type) and, of a choice, its values.
type field struct {
	typ    string
	values []string
}

// NewCatalog reads the catalog workflows gives.
func NewCatalog(triggers, steps []workflows.Kind) Catalog {
	return Catalog{triggers: fieldsOf(triggers), steps: fieldsOf(steps)}
}

func fieldsOf(kinds []workflows.Kind) map[string]map[string]field {
	out := map[string]map[string]field{}
	for _, k := range kinds {
		fields := map[string]field{}
		props, _ := k.Fields["properties"].(map[string]any)
		for name, v := range props {
			s, _ := v.(map[string]any)
			typ, _ := s["x-field-type"].(string)
			fields[name] = field{typ: typ, values: enumOf(s["enum"])}
		}
		out[k.Kind] = fields
	}
	return out
}

// enumOf is a JSON Schema enum of texts, built in Go or read from JSON.
func enumOf(v any) []string {
	switch e := v.(type) {
	case []string:
		return e
	case []any:
		out := make([]string, 0, len(e))
		for _, item := range e {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}
