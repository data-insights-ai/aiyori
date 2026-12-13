// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package apidocs

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

// typeOf names a schema's type in Markdown; a component links to its
// entry on the schemas page at schemas.
func typeOf(ref *openapi3.SchemaRef, schemas string) string {
	if ref == nil {
		return "any"
	}
	if ref.Ref != "" {
		name := path.Base(ref.Ref)
		return fmt.Sprintf("[%s](%s#%s)", name, schemas, anchor(name))
	}
	v := ref.Value
	if v == nil {
		return "any"
	}
	if alt := alternatives(v, schemas); alt != "" {
		return alt
	}
	var t string
	switch {
	case v.Type.Is("array"):
		t = "array of " + typeOf(v.Items, schemas)
	case v.AdditionalProperties.Schema != nil:
		t = "map of " + typeOf(v.AdditionalProperties.Schema, schemas)
	case v.Type.IsEmpty():
		t = "any"
	default:
		t = strings.Join(v.Type.Slice(), " or ")
	}
	if v.Format != "" {
		t += " (" + v.Format + ")"
	}
	if len(v.Enum) > 0 {
		values := make([]string, len(v.Enum))
		for i, e := range v.Enum {
			values[i] = fmt.Sprintf("`%v`", e)
		}
		t += ": " + strings.Join(values, ", ")
	}
	if v.Nullable {
		t += " or null"
	}
	return t
}

func alternatives(v *openapi3.Schema, schemas string) string {
	join := func(refs openapi3.SchemaRefs, word string) string {
		names := make([]string, len(refs))
		for i, r := range refs {
			names[i] = typeOf(r, schemas)
		}
		return strings.Join(names, word)
	}
	switch {
	case len(v.OneOf) > 0:
		return "one of " + join(v.OneOf, ", ")
	case len(v.AnyOf) > 0:
		return "any of " + join(v.AnyOf, ", ")
	case len(v.AllOf) > 0:
		return "all of " + join(v.AllOf, ", ")
	}
	return ""
}

// properties is a table of an object's properties, or nothing when it
// has none.
func properties(b *strings.Builder, v *openapi3.Schema, schemas string) {
	props := collect(v)
	if len(props) == 0 {
		return
	}
	required := map[string]bool{}
	for _, r := range requiredOf(v) {
		required[r] = true
	}
	b.WriteString("| Property | Type | Required | Description |\n|---|---|---|---|\n")
	for _, name := range slices.Sorted(maps.Keys(props)) {
		p := props[name]
		desc := ""
		if p.Value != nil {
			desc = p.Value.Description
		}
		fmt.Fprintf(b, "| `%s` | %s | %s | %s |\n", name, typeOf(p, schemas), YesNo(required[name]), Cell(desc))
	}
	b.WriteString("\n")
}

// collect is an object's properties, those of allOf's parts included.
func collect(v *openapi3.Schema) openapi3.Schemas {
	props := openapi3.Schemas{}
	for _, part := range v.AllOf {
		if part.Value != nil {
			maps.Copy(props, collect(part.Value))
		}
	}
	maps.Copy(props, v.Properties)
	return props
}

func requiredOf(v *openapi3.Schema) []string {
	r := slices.Clone(v.Required)
	for _, part := range v.AllOf {
		if part.Value != nil {
			r = append(r, requiredOf(part.Value)...)
		}
	}
	return r
}

// YesNo is a table's answer to a question of yes or no.
func YesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// exampleJSON is an example of a value of the schema: the contract's
// example where it has one, otherwise one made from the types.
func exampleJSON(ref *openapi3.SchemaRef) string {
	raw, err := json.Marshal(example(ref, map[string]bool{}), json.Deterministic(true), jsontext.WithIndent("  "))
	if err != nil {
		return "{}"
	}
	return string(raw)
}

// maxDepth bounds an example of nested objects.
const maxDepth = 5

// expandable reports whether an example may go into ref: not a cycle,
// not deeper than maxDepth.
func expandable(ref *openapi3.SchemaRef, seen map[string]bool) bool {
	return ref != nil && ref.Value != nil && len(seen) <= maxDepth && (ref.Ref == "" || !seen[ref.Ref])
}

func example(ref *openapi3.SchemaRef, seen map[string]bool) any {
	if !expandable(ref, seen) {
		return nil
	}
	if ref.Ref != "" {
		seen[ref.Ref] = true
		defer delete(seen, ref.Ref)
	}
	v := ref.Value
	switch {
	case v.Example != nil:
		return v.Example
	case len(v.Enum) > 0:
		return v.Enum[0]
	case len(v.OneOf) > 0:
		return example(v.OneOf[0], seen)
	case len(v.AnyOf) > 0:
		return example(v.AnyOf[0], seen)
	case v.Type.Is("array"):
		return array(v, seen)
	case v.Type.Is("object") || len(v.AllOf) > 0 || len(v.Properties) > 0:
		return object(v, seen)
	}
	return scalar(v)
}

// object is an example of an object with its required properties only,
// or its first two when it requires none: an example shows what a call
// needs, and the schema's table lists the rest.
func object(v *openapi3.Schema, seen map[string]bool) any {
	props := collect(v)
	names := requiredOf(v)
	if len(names) == 0 {
		names = slices.Sorted(maps.Keys(props))
		names = names[:min(2, len(names))]
	}
	out := map[string]any{}
	for _, name := range names {
		if e := example(props[name], seen); e != nil {
			out[name] = e
		}
	}
	if s := v.AdditionalProperties.Schema; s != nil && len(out) == 0 {
		out["key"] = example(s, seen)
	}
	return out
}

// array is an example of an array with as many items as it needs.
func array(v *openapi3.Schema, seen map[string]bool) any {
	item := example(v.Items, seen)
	if item == nil {
		return []any{}
	}
	items := []any{item}
	for uint64(len(items)) < v.MinItems {
		items = append(items, item)
	}
	return items
}

// text is an example string as long as the schema allows. A pattern
// needs the contract's example: the test of every body example finds a
// schema without one.
func text(v *openapi3.Schema) string {
	s := "text"
	for uint64(len(s)) < v.MinLength {
		s += "x"
	}
	for v.MaxLength != nil && uint64(len(s)) > *v.MaxLength {
		s = s[:len(s)-1]
	}
	return s
}

// formats are example values of string formats.
var formats = map[string]string{
	"uuid":      "0193a0c4-5e1f-7a3b-9c2d-4e5f6a7b8c9d",
	"date-time": "2026-03-02T09:30:00Z",
	"date":      "2026-03-02",
	"email":     "ada@example.org",
	"uri":       "https://example.org/",
	"byte":      "aGVsbG8=",
	"duration":  "PT1H",
}

func scalar(v *openapi3.Schema) any {
	switch {
	case v.Default != nil:
		return v.Default
	case v.Type.Is("integer"):
		if v.Min != nil {
			return int64(*v.Min)
		}
		return 1
	case v.Type.Is("number"):
		return 1.5
	case v.Type.Is("boolean"):
		return false
	case v.Type.Is("string"):
		if f, ok := formats[v.Format]; ok {
			return f
		}
		return text(v)
	}
	return nil
}
