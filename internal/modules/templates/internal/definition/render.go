// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

import (
	"encoding/json/v2"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// put puts the values in: a typed field's whole parameter as its typed
// value, a text field's parameters as text. Any other reference stays
// as written, for the workflow's engine to resolve in each run. A text
// whose references differ once the values are in is refused: a value's
// single braces, beside the text's or another value's, would make a
// reference to a run's data (docs/explanation/templates.md, "Rendering").
func (c *checker) put(values map[string]any, channels map[uuid.UUID]string) visit {
	withIDs, withNames := textIDs(values), textNames(values, channels)
	return func(_ string, s slot, v any) any {
		texts := withIDs
		if s.names {
			texts = withNames
		}
		str, ok := v.(string)
		if !ok {
			return v
		}
		if m := wholeParam.FindStringSubmatch(str); m != nil && len(s.accepts) > 0 {
			// The value is shared, not copied, but what marshals the
			// rendered parts writes it out once per field.
			if !c.grow(c.sizes[m[1]]) {
				return v
			}
			return values[m[1]]
		}
		first := paramRef.FindStringSubmatch(str)
		if !s.text || first == nil {
			return v
		}
		// The size is counted before the text is built: a short reference
		// named many times would otherwise grow a definition within
		// MaxBytes into a render many times larger.
		if !c.grow(renderedSize(str, texts)) {
			return v
		}
		rendered := putText(str, texts)
		if !slices.Equal(workflows.References(rendered), runReferences(str)) {
			c.add("/"+first[1], CodeJoinedReference, nil)
			return v
		}
		return rendered
	}
}

// putText is str with its parameters' text values put in.
func putText(str string, values map[string]any) string {
	return paramRef.ReplaceAllStringFunc(str, func(ref string) string {
		text, _ := values[paramRef.FindStringSubmatch(ref)[1]].(string)
		return text
	})
}

// grow adds n bytes to what the render puts out and reports whether it
// stays within MaxBytes; passing it is one problem, at the definition.
func (c *checker) grow(n int) bool {
	c.rendered += n
	if c.rendered <= MaxBytes {
		return true
	}
	if !c.tooLarge {
		c.tooLarge = true
		c.add("", workflows.CodeTooLarge, workflows.Params{"max": MaxBytes})
	}
	return false
}

// valueSizes are the values' sizes as JSON, which is how a whole field's
// value is written out.
func valueSizes(values map[string]any) map[string]int {
	sizes := make(map[string]int, len(values))
	for name, v := range values {
		b, err := json.Marshal(v)
		if err != nil {
			continue
		}
		sizes[name] = len(b)
	}
	return sizes
}

// renderedSize is the length of str once its parameters' text values are
// put in.
func renderedSize(str string, values map[string]any) int {
	n := len(str)
	for _, m := range paramRef.FindAllStringSubmatchIndex(str, -1) {
		text, _ := values[str[m[2]:m[3]]].(string)
		n += len(text) - (m[1] - m[0])
	}
	return n
}

// runReferences are the references of text a run resolves: all but the
// parameters.
func runReferences(text string) []string {
	var out []string
	for _, ref := range workflows.References(text) {
		if !strings.HasPrefix(ref, "params.") {
			out = append(out, ref)
		}
	}
	return out
}

// Part is a rendered part: its index in the definition, its kind and its
// fields with the values put in. A membership or a workflow part is one
// per channel of a channels parameter.
type Part struct {
	Index  int
	Kind   string
	Fields map[string]any
}

// Render checks values against d's parameters and puts them into each
// part of d, a checked definition. A value with two opening braces is
// refused, so no value becomes a reference to a run's data. The
// problems' paths are the values' names (/<name>), or "" for a render
// past MaxBytes. Where a part names what another creates it holds an
// example, as that does not exist yet, and a channel's name in a text is
// its id (RenderIn).
func Render(d Definition, values map[string]any, cat Catalog) ([]Part, []Problem) {
	return RenderIn(d, values, Known{}, cat)
}

// Known is what applying knows of the workspace beyond the values: the
// ids of the parts it created so far, by the names (`as`) others have for
// them, and the names of the channels the applier reads.
type Known struct {
	Created  map[string]uuid.UUID
	Channels map[uuid.UUID]string
}

// RenderIn is Render in a workspace of which known is known.
func RenderIn(d Definition, values map[string]any, known Known, cat Catalog) ([]Part, []Problem) {
	c := &checker{cat: cat, channels: d.MaxChannels}
	for _, p := range d.Parameters {
		v, ok := values[p.Name]
		if !ok {
			c.add("/"+p.Name, workflows.CodeNeeded, nil)
			continue
		}
		c.value("/"+p.Name, p, v)
	}
	for _, name := range sortedKeys(values) {
		if !slices.ContainsFunc(d.Parameters, func(p Parameter) bool { return p.Name == name }) {
			c.add("/"+name, CodeUnknownParameter, workflows.Params{"name": name})
		}
	}
	if len(c.problems) > 0 {
		return nil, c.problems
	}
	values = withParts(d, values, known.Created)
	c.sizes = valueSizes(values)
	var parts []Part
	for i, m := range d.Parts {
		kind, _ := m["kind"].(string)
		for _, one := range eachChannel(m, values) {
			parts = append(parts, Part{Index: i, Kind: kind, Fields: walkPart(itemPath("/parts", i), m, cat, c.put(one, known.Channels))})
		}
	}
	if len(c.problems) > 0 {
		return nil, c.problems
	}
	return parts, nil
}

// WithAssistant is a rendered workflow part's fields with the template's
// assistant, {"example": "<label>"} where the definition names it, as
// the assistant's id: applying fills it once the assistant exists, or
// with an existing one before the preview (docs/explanation/templates.md).
func WithAssistant(p Part, id string, cat Catalog) map[string]any {
	if p.Kind != KindWorkflow {
		return p.Fields
	}
	return walkPart("", p.Fields, cat, func(_ string, s slot, v any) any {
		if s.example {
			return id
		}
		return v
	})
}
