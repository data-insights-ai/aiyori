// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// A parameter is written {{params.<name>}}. A workflow writes a run's
// values in the same braces ({{trigger.x}}); they never meet, as only a
// reference that starts with params. is a template's (docs/explanation/templates.md,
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
	// ids is a text that takes a channel or a data set too, as its id;
	// names one that takes a channel, as its name.
	ids, names bool
	// url is an address outside a run calls, which takes no parameter.
	url bool
}

var (
	none     = slot{}
	textSlot = slot{text: true}
	// namingSlot is a workflow's text: its name and what its steps say.
	namingSlot = slot{text: true, names: true}
	// textTypes are the parameters put in as text.
	textTypes = []Type{TypeText, TypeChoice, TypeTimeOfDay, TypeTimeZone}
	// idTypes are those put in a document's text as their id.
	idTypes = []Type{TypeChannel, typeDataSet}
	// places are the place of a membership or a workflow part, which is
	// applied once per channel of a channels parameter; place is the one
	// of a data set or a document.
	place  = slot{accepts: []Type{TypeChannel}, target: true, whole: true}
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
		case fd.typ == "steps" || name == "recover":
			out[name] = walkSteps(p, item, cat, f)
		case fd.typ == "branches":
			out[name] = walkBranches(p, item, cat, f)
		case fd.typ == "comparisons":
			// Only an operand is text; a value is a run's reference.
			out[name] = walkObjects(p, item, "operand", f)
		default:
			out[name] = walkField(p, item, fd, f)
		}
	}
	return out
}

// walkBranches walks a parallel step's branches, each with its steps.
func walkBranches(path string, v any, cat Catalog, f visit) any {
	items, ok := v.([]any)
	if !ok {
		return walkAny(path, v, none, f)
	}
	out := make([]any, len(items))
	for i, item := range items {
		// A branch holds its steps, as a workflow does beside its trigger.
		out[i] = walkWorkflow(itemPath(path, i), item, cat, f)
	}
	return out
}

// walkField walks a field of the catalog by its type. A list's items may
// each take a parameter of the item's type, or text.
func walkField(path string, v any, fd field, f visit) any {
	if _, list := v.([]any); list {
		switch fd.typ {
		case "weekdays":
			return f(path, slotOf(fd), v) // one value: a parameter is the whole list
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
		return namingSlot
	case "place":
		return slot{accepts: []Type{TypeChannel, typeDirect}, target: true}
	case "dataSet":
		return slot{accepts: []Type{typeDataSet}, target: true, whole: true}
	case "person":
		return slot{accepts: []Type{TypePerson}, target: true}
	case "agent":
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
	case "url":
		return slot{url: true}
	case "message", "entry", "document", "workflow", "connector":
		// Only a run gives one: no parameter stands for it.
		return slot{target: true}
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
			c.templateAgent(path, v)
			return v
		case s.whole && (!isText || !wholeParam.MatchString(str)),
			s.target && (!isText || !strings.Contains(str, "{{")):
			// An id of a workspace never goes into a template, and what only
			// a run gives has no parameter either.
			if len(s.accepts) == 0 {
				c.add(path, workflows.CodeReference, nil)
			} else {
				c.add(path, CodeParameterType, workflows.Params{"types": joinTypes(s.accepts)})
			}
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

// templateAgent is where the template's assistant goes:
// {"example": "<label>"}.
func (c *checker) templateAgent(path string, v any) {
	label, ok := exampleLabel(v)
	if !ok || strings.TrimSpace(label) == "" || utf8.RuneCountInString(label) > maxExampleLabel || strings.Contains(label, "{{") {
		c.add(path, CodeTemplateAgent, workflows.Params{"max": maxExampleLabel})
	}
}

// fits checks that the parameters found in str may go into slot s: as
// text, or one of the types it accepts as its whole value.
func (c *checker) fits(path string, s slot, str string, found []Parameter) {
	switch {
	case s.text:
		types := textTypes
		switch {
		case s.ids:
			types = slices.Concat(textTypes, idTypes)
		case s.names:
			types = slices.Concat(textTypes, []Type{TypeChannel})
		}
		if slices.ContainsFunc(found, func(p Parameter) bool { return !slices.Contains(types, p.Type) }) {
			c.add(path, CodeParameterType, workflows.Params{"types": joinTypes(types)})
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
