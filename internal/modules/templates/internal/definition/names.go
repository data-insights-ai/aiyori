// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

// What one part creates and another names: the field `as` of a channel, an
// agent or a data set part is a name the others write like a parameter's,
// {{params.<as>}}. Until it exists the reference is an example, its label;
// then its id (docs/explanation/templates.md, "Applying").

import (
	"encoding/json/v2"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// named are the kinds with an `as`: the type of what it names, and the
// field whose text is its label.
var named = map[string]struct {
	typ   Type
	label string
}{
	KindChannel: {TypeChannel, "name"},
	KindAgent:   {typeDirect, "displayName"},
	KindDataSet: {typeDataSet, "name"},
}

// partNames checks each part's `as`, a parameter's name none of params or
// another part has, and returns the names as parameters, which every part
// may name whatever its position.
func (c *checker) partNames(items []any, params []Parameter) []Parameter {
	taken := map[string]bool{}
	for _, p := range params {
		taken[p.Name] = true
	}
	var out []Parameter
	for i, item := range items {
		m, _ := item.(map[string]any)
		kind, _ := m["kind"].(string)
		of, known := named[kind]
		if !known || !has(m, "as") {
			continue
		}
		path := itemPath("/parts", i) + "/as"
		name, ok := m["as"].(string)
		switch {
		case !ok || len(name) > maxParameterName || !parameterName.MatchString(name):
			c.add(path, CodeParameterName, workflows.Params{"max": maxParameterName})
		case taken[name]:
			c.add(path, CodeDuplicateName, workflows.Params{"name": name})
		default:
			taken[name] = true
			out = append(out, Parameter{Name: name, Type: of.typ})
		}
	}
	return out
}

// perChannel are params as part m names them: the channels parameter it is
// rendered once per channel of is one channel in it.
func perChannel(params []Parameter, m map[string]any) []Parameter {
	name, ok := channelParam(m)
	if !ok {
		return params
	}
	out := make([]Parameter, len(params))
	for i, p := range params {
		if p.Name == name && p.Type == TypeChannels {
			p.Type = TypeChannel
		}
		out[i] = p
	}
	return out
}

// channelParam is the name part m has in its channelId.
func channelParam(m map[string]any) (string, bool) {
	place, _ := m["channelId"].(string)
	return ParameterIn(place)
}

// ParameterIn is the name of the parameter that is all of text.
func ParameterIn(text string) (string, bool) {
	name := wholeParam.FindStringSubmatch(text)
	if name == nil {
		return "", false
	}
	return name[1], true
}

// Refers reports whether a text of part m names the parameter, or the
// part whose `as` it is, name.
func Refers(m map[string]any, name string) bool {
	raw, err := json.Marshal(m)
	if err != nil || name == "" {
		return false
	}
	return slices.ContainsFunc(paramRef.FindAllSubmatch(raw, -1), func(ref [][]byte) bool { return string(ref[1]) == name })
}

// eachChannel are the values part m is rendered with, once per channel of
// a channels parameter in its channelId.
func eachChannel(m, values map[string]any) []map[string]any {
	name, _ := channelParam(m)
	channels, several := values[name].([]any)
	if !several {
		return []map[string]any{values}
	}
	out := make([]map[string]any, len(channels))
	for i, ch := range channels {
		out[i] = maps.Clone(values)
		out[i][name] = ch
	}
	return out
}

// withParts are values with each part's `as`: the id of what it created
// once created has it, else an example of its label.
func withParts(d Definition, values map[string]any, created map[string]uuid.UUID) map[string]any {
	out := make(map[string]any, len(values))
	maps.Copy(out, values)
	for _, m := range d.Parts {
		as, _ := m["as"].(string)
		if as == "" {
			continue
		}
		if id, ok := created[as]; ok {
			out[as] = id.String()
			continue
		}
		kind, _ := m["kind"].(string)
		label, _ := m[named[kind].label].(string)
		if renderedSize(label, values) > MaxBytes { // refused once rendered
			label = ""
		}
		out[as] = map[string]any{"example": partLabel(putText(label, values), as)}
	}
	return out
}

// textNames are values with a channel's name in the place of its id, and
// the label in the place of an example.
func textNames(values map[string]any, channels map[uuid.UUID]string) map[string]any {
	out := make(map[string]any, len(values))
	for name, v := range values {
		if label, example := exampleLabel(v); example {
			v = label
		} else if s, text := v.(string); text {
			if id, err := uuid.Parse(s); err == nil && channels[id] != "" {
				v = channels[id]
			}
		}
		out[name] = v
	}
	return out
}

// partLabel is name as an example's label, or as where name is none.
func partLabel(name, as string) string {
	name = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(name), "#"))
	if name == "" || !utf8.ValidString(name) || strings.Contains(name, "{{") {
		return as
	}
	if runes := []rune(name); len(runes) > maxExampleLabel {
		return string(runes[:maxExampleLabel])
	}
	return name
}

// KeyOf is what part m is known by in every version of its template: its
// `as`, else its own name, title, section or place as the definition
// writes it. An agent and a skill have none, as nothing in the format
// names them.
func KeyOf(m map[string]any) string {
	for _, field := range []string{"as", "name", "title", "section", "channelId"} {
		if key, _ := m[field].(string); key != "" {
			return field + ":" + key
		}
	}
	return ""
}

// PlaceOf is the index of the channel part that part i of d has as its
// place, false for one that names an existing channel or none.
func PlaceOf(d Definition, i int) (int, bool) {
	name, ok := channelParam(d.Parts[i])
	if !ok {
		return 0, false
	}
	for j, part := range d.Parts {
		if as, _ := part["as"].(string); part["kind"] == KindChannel && as == name {
			return j, true
		}
	}
	return 0, false
}
