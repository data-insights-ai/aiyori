// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package protocol

import (
	"encoding/json/v2"
	"strings"
)

// Operation is one operation of a PatchOp message.
type Operation struct {
	Op    string `json:"op"`
	Path  string `json:"path,omitempty"`
	Value any    `json:"value,omitempty"`
}

// MaxOperations bounds one PATCH, as Entra sends one per attribute.
const MaxOperations = 1000

// ParsePatch reads a PatchOp message.
func ParsePatch(body []byte) ([]Operation, error) {
	var msg struct {
		Schemas    []string    `json:"schemas"`
		Operations []Operation `json:"Operations"`
	}
	if err := json.Unmarshal(body, &msg, json.MatchCaseInsensitiveNames(true)); err != nil {
		return nil, refuse(InvalidSyntax, "the body is no PatchOp message")
	}
	if len(msg.Operations) == 0 || len(msg.Operations) > MaxOperations {
		return nil, refuse(InvalidValue, "Operations: 1 to %d", MaxOperations)
	}
	return msg.Operations, nil
}

// Apply applies ops to resource, a resource as its JSON object, in order.
func Apply(resource map[string]any, ops []Operation) error {
	for _, op := range ops {
		if err := apply(resource, strings.ToLower(op.Op), op.Path, op.Value); err != nil {
			return err
		}
	}
	return nil
}

func apply(resource map[string]any, op, rawPath string, value any) error {
	if op != "add" && op != "replace" && op != "remove" {
		return refuse(InvalidSyntax, "op: add, replace or remove")
	}
	if strings.TrimSpace(rawPath) == "" {
		// Entra's and RFC 7644's form: the value is an object of paths.
		fields, ok := value.(map[string]any)
		if op == "remove" || !ok {
			return refuse(NoTarget, "path: required here")
		}
		for k, v := range fields {
			if err := apply(resource, op, k, v); err != nil {
				return err
			}
		}
		return nil
	}
	p, err := ParsePath(rawPath)
	if err != nil || p.Extension {
		return err
	}
	if op == "remove" {
		return remove(resource, p, value)
	}
	return set(resource, p, value, op == "replace")
}

// set adds or replaces the value at p.
func set(resource map[string]any, p Path, value any, replace bool) error {
	cur, _ := get(resource, p.Attr)
	switch {
	case p.Filter == nil && p.Sub == "":
		values, isList := value.([]any)
		if had, ok := cur.([]any); ok && isList && !replace {
			value = merged(had, values)
		}
		// A complex value sets the sub-attributes it names and leaves the
		// others (RFC 7644, section 3.5.2).
		if had, ok := cur.(map[string]any); ok {
			if subs, ok := value.(map[string]any); ok {
				for k, v := range subs {
					put(had, k, v)
				}
				value = had
			}
		}
		put(resource, p.Attr, value)
	case p.Filter == nil:
		obj, ok := cur.(map[string]any)
		if !ok {
			if _, list := cur.([]any); list {
				return refuse(InvalidPath, "path: %s is multi-valued; filter it", p.Attr)
			}
			obj = map[string]any{}
		}
		put(obj, p.Sub, value)
		put(resource, p.Attr, obj)
	default:
		put(resource, p.Attr, setFiltered(asList(cur), p, value))
	}
	return nil
}

// setFiltered sets the elements the filter selects (their sub-attribute,
// or the whole element), adding one when none matches, as Entra expects
// of emails[type eq "work"].value.
func setFiltered(list []any, p Path, value any) []any {
	found := false
	for i, el := range list {
		if !p.Filter.matches(el) {
			continue
		}
		found = true
		if p.Sub == "" {
			list[i] = value
			continue
		}
		obj, _ := el.(map[string]any)
		put(obj, p.Sub, value)
	}
	if found {
		return list
	}
	if p.Sub == "" {
		return append(list, value)
	}
	return append(list, map[string]any{p.Filter.Attr: p.Filter.Value, p.Sub: value})
}

// remove takes away the value at p; for a multi-valued attribute without
// a filter and with a value (Entra's members removal), the elements of
// that value only.
func remove(resource map[string]any, p Path, value any) error {
	cur, _ := get(resource, p.Attr)
	switch {
	case p.Filter == nil && p.Sub == "":
		values, isList := value.([]any)
		had, ok := cur.([]any)
		if ok && isList && len(values) > 0 {
			put(resource, p.Attr, without(had, values))
			return nil
		}
		del(resource, p.Attr)
	case p.Filter == nil:
		if obj, ok := cur.(map[string]any); ok {
			del(obj, p.Sub)
		}
	default:
		var kept []any
		for _, el := range asList(cur) {
			switch {
			case !p.Filter.matches(el):
				kept = append(kept, el)
			case p.Sub != "":
				obj, _ := el.(map[string]any)
				del(obj, p.Sub)
				kept = append(kept, obj)
			}
		}
		put(resource, p.Attr, kept)
	}
	return nil
}

// merged is had with the values it lacks, compared by their "value".
func merged(had, values []any) []any {
	out := append([]any(nil), had...)
	for _, v := range values {
		if !containsValue(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func without(had, values []any) []any {
	var out []any
	for _, el := range had {
		if !containsValue(values, el) {
			out = append(out, el)
		}
	}
	return out
}

func containsValue(list []any, v any) bool {
	want := valueOf(v)
	for _, el := range list {
		if strings.EqualFold(valueOf(el), want) {
			return true
		}
	}
	return false
}

// valueOf is an element's "value", or the element itself as text.
func valueOf(el any) string {
	if m, ok := el.(map[string]any); ok {
		v, _ := get(m, "value")
		return text(v)
	}
	return text(el)
}

func asList(v any) []any {
	list, _ := v.([]any)
	return list
}

// get, put and del read and write an attribute by its name, which SCIM
// compares without case.
func get(m map[string]any, name string) (any, bool) {
	if v, ok := m[name]; ok {
		return v, true
	}
	for k, v := range m {
		if strings.EqualFold(k, name) {
			return v, true
		}
	}
	return nil, false
}

func put(m map[string]any, name string, v any) {
	del(m, name)
	m[name] = v
}

func del(m map[string]any, name string) {
	for k := range m {
		if strings.EqualFold(k, name) {
			delete(m, k)
		}
	}
}
