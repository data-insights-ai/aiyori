// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

import (
	"regexp"
	"slices"
)

// Schema is a kind as the catalog gives it: the JSON Schema of its fields
// and of its results.
type Schema struct {
	Kind    string
	Fields  map[string]any
	Results map[string]any
}

// Catalog returns the trigger and step kinds as JSON Schema, in the
// order of Triggers and Steps.
func Catalog() (triggers, steps []Schema) {
	for _, k := range Triggers {
		triggers = append(triggers, schemaOf(k, nil))
	}
	for _, k := range Steps {
		steps = append(steps, schemaOf(k, failureFields))
	}
	return triggers, steps
}

func schemaOf(k Kind, shared []Field) Schema {
	props := map[string]any{"kind": map[string]any{"const": k.Name}}
	required := []string{"kind"}
	// JSON Schema's properties have no order; x-order gives an editor the
	// catalog's, so a form reads as the kind was written.
	if shared != nil {
		props["id"] = map[string]any{"type": "string", "pattern": stepID.String(), "description": "the step's id, unique in the definition", "x-order": 0}
		required = append(required, "id")
	}
	for i, f := range slices.Concat(k.Fields, shared) {
		s := fieldSchema(f)
		s["x-order"] = i + 1
		props[f.Name] = s
		if f.Required {
			required = append(required, f.Name)
		}
	}
	results := map[string]any{}
	for name, t := range k.Results {
		r := map[string]any{"x-value-type": string(t)}
		if values, ok := k.ResultValues[name]; ok {
			r["enum"] = values
		}
		results[name] = r
	}
	schema := map[string]any{"type": "object", "properties": results}
	if len(k.Open) > 0 {
		// An open result's names come from outside (open.go): each a text.
		open := map[string]any{}
		for _, o := range k.Open {
			open["^"+regexp.QuoteMeta(o)+"[A-Za-z0-9_-]{1,64}$"] = map[string]any{"x-value-type": string(ValueText)}
		}
		schema["patternProperties"] = open
	}
	return Schema{
		Kind:    k.Name,
		Fields:  map[string]any{"type": "object", "additionalProperties": false, "required": required, "properties": props},
		Results: schema,
	}
}

// fieldSchema is a field's JSON Schema. x-field-type tells the editor
// which control to show and that a target takes an id or a reference;
// x-scope that only a workflow of that scope may set it (Field.Only).
func fieldSchema(f Field) map[string]any {
	s := map[string]any{"x-field-type": string(f.Type)}
	if f.Doc != "" {
		s["description"] = f.Doc
	}
	if f.Only != "" {
		s["x-scope"] = f.Only // the editor shows it only for a workflow of that scope
	}
	switch f.Type {
	case FieldText:
		s["type"], s["minLength"], s["maxLength"] = "string", 1, f.Max
	case FieldNumber:
		s["type"], s["minimum"], s["maximum"] = "integer", f.Min, f.Max
	case FieldBoolean:
		s["type"] = "boolean"
	case FieldChoice:
		s["type"], s["enum"] = "string", f.Values
	case FieldTimeOfDay:
		s["type"], s["pattern"] = "string", timeOfDay.String()
	case FieldCommand:
		s["type"], s["pattern"] = "string", command.String()
	case FieldTimeZone, FieldPattern, FieldPlace, FieldPerson, FieldAgent, FieldWorkflow, FieldConnector, FieldDataSet, FieldMessage, FieldEntry, FieldDocument:
		s["type"] = "string"
	case FieldURL:
		s["type"], s["format"], s["maxLength"] = "string", "uri", maxURL
	case FieldFields, FieldCells:
		s["type"], s["minProperties"], s["maxProperties"] = "object", 1, f.Max
		s["propertyNames"] = map[string]any{"pattern": openName.String()}
		s["additionalProperties"] = map[string]any{"type": "string", "minLength": 1, "maxLength": maxFieldValue}
	default:
		s["type"] = "array"
		s["minItems"], s["maxItems"] = listMin(f), listMax(f)
		s["items"] = itemSchema(f.Type)
	}
	return s
}

func listMax(f Field) int {
	switch f.Type {
	case FieldTimes:
		return maxTimes
	case FieldWeekdays:
		return len(weekdays)
	case FieldWords:
		return maxWords
	case FieldSteps:
		return MaxSteps
	}
	return f.Max
}

func itemSchema(t FieldType) map[string]any {
	switch t {
	case FieldTimes:
		return map[string]any{"type": "string", "pattern": timeOfDay.String()}
	case FieldWeekdays:
		return map[string]any{"type": "string", "enum": weekdays}
	case FieldWords:
		return map[string]any{"type": "string", "minLength": 1, "maxLength": maxWordLen}
	case FieldLabels:
		return map[string]any{"type": "string", "minLength": 1, "maxLength": maxLabelLen}
	case FieldPeople:
		return map[string]any{"type": "string", "x-field-type": string(FieldPerson)}
	case FieldComparisons:
		return map[string]any{"type": "object", "required": []string{"value", "op"}, "properties": map[string]any{
			"value":   map[string]any{"type": "string", "description": "one {{reference}}"},
			"op":      map[string]any{"type": "string", "enum": []string{"equals", "contains", "greater", "empty"}},
			"operand": map[string]any{"type": "string", "maxLength": maxOperand},
		}}
	case FieldBranches:
		return map[string]any{"type": "object", "description": "a branch", "required": []string{"steps"}, "additionalProperties": false,
			"properties": map[string]any{"steps": map[string]any{"type": "array", "minItems": 1, "maxItems": MaxSteps, "items": itemSchema(FieldSteps)}}}
	}
	return map[string]any{"type": "object", "description": "a step", "required": []string{"kind", "id"}}
}
