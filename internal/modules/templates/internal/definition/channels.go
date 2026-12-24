// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

// A channel part: a new channel other parts may name as their place. Its
// field `as` is the name they do so by, as they name a channel parameter:
// {{params.<as>}}. Until the channel exists the reference is an example,
// the channel's name; then its id (docs/explanation/templates.md,
// "Applying").

import (
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// channelKinds are the kinds of channel a part creates.
var channelKinds = []string{string(chat.KindPublic), string(chat.KindPrivate)}

const (
	// maxMembers is how many entries a channel part's members have, a
	// people parameter being one parameter's targets.
	maxMembers = 30
	maxLabels  = 20
)

// channelNames checks each channel part's `as`, a parameter's name none
// of params or another channel has, and returns the names as channel
// parameters, which every part may name whatever its position.
func (c *checker) channelNames(items []any, params []Parameter) []Parameter {
	taken := map[string]bool{}
	for _, p := range params {
		taken[p.Name] = true
	}
	var out []Parameter
	for i, item := range items {
		m, _ := item.(map[string]any)
		if m["kind"] != KindChannel || !has(m, "as") {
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
			out = append(out, Parameter{Name: name, Type: TypeChannel})
		}
	}
	return out
}

// channel checks a channel part's fields for their form; its name and
// topic are chat's to check once rendered (CheckParts).
func (c *checker) channel(path string, m map[string]any) {
	if s, isText := m["channelKind"].(string); has(m, "channelKind") && !strings.Contains(s, "{{") {
		if !isText {
			c.add(path+"/channelKind", workflows.CodeOneOf, workflows.Params{"values": strings.Join(channelKinds, ", ")})
		} else {
			c.oneOf(path+"/channelKind", s, channelKinds)
		}
	}
	for _, name := range []string{"name", "topic"} {
		if _, isText := m[name].(string); has(m, name) && !isText {
			c.add(path+"/"+name, workflows.CodeText, workflows.Params{"max": MaxBytes})
		}
	}
	if items, isList := m["labels"].([]any); isList {
		c.list(path+"/labels", items, maxLabels, func(path string, v any) {
			if _, isText := v.(string); !isText {
				c.add(path, workflows.CodeText, workflows.Params{"max": MaxBytes})
			}
		})
	}
	if items, isList := m["members"].([]any); isList {
		c.list(path+"/members", items, maxMembers, func(string, any) {})
	}
}

// walkChannel walks a field of a channel part. Members are a people
// parameter or a list of person parameters, guests an addresses
// parameter, labels a words parameter or a list of texts: no person and
// no address of a workspace goes into a template.
func walkChannel(path, name string, v any, f visit) any {
	_, list := v.([]any)
	whole := func(t Type) slot { return slot{accepts: []Type{t}, target: true, whole: true} }
	switch {
	case name == "members" && list:
		return walkItems(path, v, whole(TypePerson), f)
	case name == "members":
		return f(path, whole(TypePeople), v)
	case name == "guests":
		return f(path, whole(TypeAddresses), v)
	case name == "labels" && !list:
		return f(path, whole(TypeWords), v)
	}
	return walkAny(path, v, partFields[KindChannel].slots[name], f)
}

func walkItems(path string, v any, s slot, f visit) any {
	items, _ := v.([]any)
	out := make([]any, len(items))
	for i, item := range items {
		out[i] = f(itemPath(path, i), s, item)
	}
	return out
}

// withChannels are values with each channel part's `as`: the channel's id
// once created has it, else an example of the channel's name.
func withChannels(d Definition, values map[string]any, created map[string]uuid.UUID) map[string]any {
	out := make(map[string]any, len(values))
	for name, v := range values {
		out[name] = v
	}
	for _, m := range d.Parts {
		as, _ := m["as"].(string)
		if as == "" {
			continue
		}
		if id, ok := created[as]; ok {
			out[as] = id.String()
			continue
		}
		name, _ := m["name"].(string)
		if renderedSize(name, values) > MaxBytes { // refused once rendered
			name = ""
		}
		out[as] = map[string]any{"example": channelLabel(putText(name, values), as)}
	}
	return out
}

// channelLabel is name as an example's label, or as where name is none.
func channelLabel(name, as string) string {
	name = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(name), "#"))
	if name == "" || !utf8.ValidString(name) || strings.Contains(name, "{{") {
		return as
	}
	if runes := []rune(name); len(runes) > maxExampleLabel {
		return string(runes[:maxExampleLabel])
	}
	return name
}

// PlaceOf is the index of the channel part that part i of d has as its
// place, false for one that names an existing channel or none.
func PlaceOf(d Definition, i int) (int, bool) {
	place, _ := d.Parts[i]["channelId"].(string)
	m := wholeParam.FindStringSubmatch(place)
	if m == nil {
		return 0, false
	}
	for j, part := range d.Parts {
		if as, _ := part["as"].(string); as == m[1] {
			return j, true
		}
	}
	return 0, false
}

// channelProblems are what chat refuses of a channel's name and topic.
func channelProblems(path string, fields map[string]any) []Problem {
	var out []Problem
	name, _ := fields["name"].(string)
	if _, err := chat.NormalizeChannelName(name); err != nil {
		out = append(out, refused(path+"/name", "chat", err))
	}
	topic, _ := fields["topic"].(string)
	if _, err := chat.NormalizeTopic(topic); err != nil {
		out = append(out, refused(path+"/topic", "chat", err))
	}
	return out
}
