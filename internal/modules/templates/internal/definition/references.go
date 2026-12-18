// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// A parameter is written {{params.<name>}}. A workflow writes a run's
// values in the same braces ({{trigger.x}}); they never meet, as only a
// reference that starts with params. is a template's (ADR 0039,
// "Rendering").
var (
	paramRef   = regexp.MustCompile(`\{\{\s*params\.([^{}]*?)\s*\}\}`)
	wholeParam = regexp.MustCompile(`^\{\{\s*params\.([^{}]*?)\s*\}\}$`)
)

// slot is what a field takes. A text field takes a parameter put in as
// text; a typed field one of the types it accepts, as its whole value; a
// place or a person (target) a parameter or a run's reference, never an
// id of a workspace; the template's assistant ({"example": "<label>"})
// only that, filled when it is applied. Any other field takes none.
type slot struct {
	text    bool
	accepts []Type
	// values are a choice field's: a choice parameter there offers none
	// beyond them.
	values  []string
	target  bool
	example bool
	// whole takes only one parameter as its whole value: a part's place,
	// which no run's value names.
	whole bool
}

var (
	none     = slot{}
	textSlot = slot{text: true}
	// textTypes are the parameters put in as text.
	textTypes = []Type{TypeText, TypeChoice, TypeTimeOfDay, TypeTimeZone}
	// places are the place of a membership or a workflow part: a workflow
	// part is applied once per channel of a channels parameter.
	places = slot{accepts: []Type{TypeChannel, TypeChannels}, target: true, whole: true}
)

// visit is called for each value a walk reaches that holds no further
// part of the format, and returns the value to put in its place.
type visit func(path string, s slot, v any) any

// walkAny walks a value whose structure is not the format's: every value
// in it is in slot s. A target or the template's assistant is one value.
func walkAny(path string, v any, s slot, f visit) any {
	if s.target || s.example {
		return f(path, s, v)
	}
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[k] = walkAny(path+"/"+k, item, s, f)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = walkAny(itemPath(path, i), item, s, f)
		}
		return out
	}
	return f(path, s, v)
}

// walkWorkflow walks a workflow part's definition by the catalog: its
// trigger and steps, with each field's slot.
func walkWorkflow(path string, v any, cat Catalog, f visit) any {
	m, ok := v.(map[string]any)
	if !ok {
		return walkAny(path, v, none, f)
	}
	out := make(map[string]any, len(m))
	for k, item := range m {
		switch k {
		case "trigger":
			out[k] = walkNode(path+"/"+k, item, cat.triggers, cat, f)
		case "steps":
			out[k] = walkSteps(path+"/"+k, item, cat, f)
		default:
			out[k] = walkAny(path+"/"+k, item, none, f)
		}
	}
	return out
}

func walkSteps(path string, v any, cat Catalog, f visit) any {
	items, ok := v.([]any)
	if !ok {
		return walkAny(path, v, none, f)
	}
	out := make([]any, len(items))
	for i, item := range items {
		out[i] = walkNode(itemPath(path, i), item, cat.steps, cat, f)
	}
	return out
}

// walkNode walks a trigger or a step: each field in the slot its type in
// the catalog gives; a field the catalog does not know takes nothing.
func walkNode(path string, v any, kinds map[string]map[string]field, cat Catalog, f visit) any {
	m, ok := v.(map[string]any)
	if !ok {
		return walkAny(path, v, none, f)
	}
	kind, _ := m["kind"].(string)
	fields := kinds[kind]
	out := make(map[string]any, len(m))
	for name, item := range m {
		p := path + "/" + name
		fd := fields[name]
		switch {
		case name == "kind" || name == "id":
			out[name] = walkAny(p, item, none, f)
		case fd.typ == "steps":
			out[name] = walkSteps(p, item, cat, f)
		case fd.typ == "comparisons":
			// Only an operand is text; a value is a run's reference.
			out[name] = walkObjects(p, item, "operand", f)
		default:
			out[name] = walkField(p, item, fd, f)
		}
	}
	return out
}

// walkField walks a field of the catalog by its type. A list's items may
// each take a parameter of the item's type, or text.
func walkField(path string, v any, fd field, f visit) any {
	if _, list := v.([]any); list {
		switch fd.typ {
		case "people":
			return walkAny(path, v, slot{}, func(path string, _ slot, v any) any {
				return f(path, slot{accepts: []Type{TypePerson}, target: true}, v)
			})
		case "times":
			return walkAny(path, v, slot{accepts: []Type{TypeTimeOfDay}}, f)
		case "words", "labels":
			return walkAny(path, v, textSlot, f)
		}
	}
	return walkAny(path, v, slotOf(fd), f)
}

// walkObjects walks a list of objects whose field text is text and whose
// other fields take nothing: a condition's comparisons, a skill's files.
func walkObjects(path string, v any, text string, f visit) any {
	items, ok := v.([]any)
	if !ok {
		return walkAny(path, v, none, f)
	}
	out := make([]any, len(items))
	for i, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			out[i] = walkAny(itemPath(path, i), item, none, f)
			continue
		}
		obj := make(map[string]any, len(m))
		for k, x := range m {
			s := none
			if k == text {
				s = textSlot
			}
			obj[k] = walkAny(itemPath(path, i)+"/"+k, x, s, f)
		}
		out[i] = obj
	}
	return out
}

// slotOf is the slot of a field of one value.
func slotOf(fd field) slot {
	switch fd.typ {
	case "text":
		return textSlot
	case "place":
		return slot{accepts: []Type{TypeChannel}, target: true}
	case "person":
		return slot{accepts: []Type{TypePerson}, target: true}
	case "assistant":
		return slot{example: true}
	case "timeOfDay":
		return slot{accepts: []Type{TypeTimeOfDay}}
	case "weekdays":
		return slot{accepts: []Type{TypeWeekdays}}
	case "timeZone":
		return slot{accepts: []Type{TypeTimeZone}}
	case "choice":
		return slot{accepts: []Type{TypeChoice}, values: fd.values}
	case "people":
		return slot{accepts: []Type{TypePeople}}
	case "words":
		return slot{accepts: []Type{TypeWords}}
	}
	return none
}

// reference checks the references of each value against the parameters,
// and records which parameters are used.
func (c *checker) reference(params []Parameter) visit {
	if c.used == nil {
		c.used = map[string]bool{}
	}
	find := func(name string) (Parameter, bool) {
		i := slices.IndexFunc(params, func(p Parameter) bool { return p.Name == name })
		if i < 0 {
			return Parameter{}, false
		}
		return params[i], true
	}
	return func(path string, s slot, v any) any {
		str, isText := v.(string)
		switch {
		case s.example:
			c.templateAssistant(path, v)
			return v
		case s.whole && (!isText || !wholeParam.MatchString(str)),
			s.target && (!isText || !strings.Contains(str, "{{")):
			// An id of a workspace never goes into a template.
			c.add(path, CodeParameterType, workflows.Params{"types": joinTypes(s.accepts)})
			return v
		}
		var found []Parameter
		for _, m := range paramRef.FindAllStringSubmatch(str, -1) {
			p, ok := find(m[1])
			if !ok {
				c.add(path, CodeUnknownParameter, workflows.Params{"name": m[1]})
				continue
			}
			c.used[p.Name] = true
			found = append(found, p)
		}
		if len(found) > 0 {
			c.fits(path, s, str, found)
		}
		return v
	}
}

// templateAssistant is where the template's assistant goes:
// {"example": "<label>"}.
func (c *checker) templateAssistant(path string, v any) {
	label, ok := exampleLabel(v)
	if !ok || strings.TrimSpace(label) == "" || utf8.RuneCountInString(label) > maxExampleLabel || strings.Contains(label, "{{") {
		c.add(path, CodeTemplateAssistant, workflows.Params{"max": maxExampleLabel})
	}
}

// fits checks that the parameters found in str may go into slot s: as
// text, or one of the types it accepts as its whole value.
func (c *checker) fits(path string, s slot, str string, found []Parameter) {
	switch {
	case s.text:
		if slices.ContainsFunc(found, func(p Parameter) bool { return !slices.Contains(textTypes, p.Type) }) {
			c.add(path, CodeParameterType, workflows.Params{"types": joinTypes(textTypes)})
		}
	case len(s.accepts) > 0:
		p := found[0]
		outside := func(v string) bool { return !slices.Contains(s.values, v) }
		if !wholeParam.MatchString(str) || !slices.Contains(s.accepts, p.Type) {
			c.add(path, CodeParameterType, workflows.Params{"types": joinTypes(s.accepts)})
		} else if p.Type == TypeChoice && len(s.values) > 0 && slices.ContainsFunc(p.Values, outside) {
			c.add(path, workflows.CodeOneOf, workflows.Params{"values": strings.Join(s.values, ", ")})
		}
	default:
		c.add(path, CodeNoParameter, nil)
	}
}

// put puts the values in: a typed field's whole parameter as its typed
// value, a text field's parameters as text. Any other reference stays
// as written, for the workflow's engine to resolve in each run. A text
// whose references differ once the values are in is refused: a value's
// single braces, beside the text's or another value's, would make a
// reference to a run's data (ADR 0039, "Rendering").
func (c *checker) put(values map[string]any) visit {
	return func(_ string, s slot, v any) any {
		str, ok := v.(string)
		if !ok {
			return v
		}
		if m := wholeParam.FindStringSubmatch(str); m != nil && len(s.accepts) > 0 {
			return values[m[1]]
		}
		first := paramRef.FindStringSubmatch(str)
		if !s.text || first == nil {
			return v
		}
		// The size is counted before the text is built: a short reference
		// named many times would otherwise grow a definition within
		// MaxBytes into a render many times larger.
		c.rendered += renderedSize(str, values)
		if c.rendered > MaxBytes {
			if !c.tooLarge {
				c.tooLarge = true
				c.add("", workflows.CodeTooLarge, workflows.Params{"max": MaxBytes})
			}
			return v
		}
		rendered := paramRef.ReplaceAllStringFunc(str, func(ref string) string {
			text, _ := values[paramRef.FindStringSubmatch(ref)[1]].(string)
			return text
		})
		if !slices.Equal(workflows.References(rendered), runReferences(str)) {
			c.add("/"+first[1], CodeJoinedReference, nil)
			return v
		}
		return rendered
	}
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
// fields with the values put in. A workflow part is one per channel of a
// channels parameter.
type Part struct {
	Index  int
	Kind   string
	Fields map[string]any
}

// Render checks values against d's parameters and puts them into each
// part of d, a checked definition. A value with two opening braces is
// refused, so no value becomes a reference to a run's data. The
// problems' paths are the values' names (/<name>).
func Render(d Definition, values map[string]any, cat Catalog) ([]Part, []Problem) {
	c := &checker{cat: cat}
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
	var parts []Part
	for i, m := range d.Parts {
		kind, _ := m["kind"].(string)
		rendered := walkPart(itemPath("/parts", i), m, cat, c.put(values))
		channels, perChannel := rendered["channelId"].([]any)
		if kind != "workflow" || !perChannel {
			parts = append(parts, Part{Index: i, Kind: kind, Fields: rendered})
			continue
		}
		for _, ch := range channels {
			one := make(map[string]any, len(rendered))
			maps.Copy(one, rendered)
			one["channelId"] = ch
			parts = append(parts, Part{Index: i, Kind: kind, Fields: one})
		}
	}
	if len(c.problems) > 0 {
		return nil, c.problems
	}
	return parts, nil
}
