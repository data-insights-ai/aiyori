// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

import (
	"cmp"
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// Type is a parameter's type: what its value is and which fields take it.
type Type string

// The parameter types (docs/explanation/templates.md, "Definition").
const (
	TypeChannel   Type = "channel"
	TypeChannels  Type = "channels"
	TypePerson    Type = "person"
	TypePeople    Type = "people"
	TypeAddresses Type = "addresses"
	TypeText      Type = "text"
	TypeWords     Type = "words"
	TypeTimeOfDay Type = "timeOfDay"
	TypeWeekdays  Type = "weekdays"
	TypeTimeZone  Type = "timeZone"
	TypeChoice    Type = "choice"
	// The types of what a part creates, named by its `as`: the applier's
	// direct conversation with the assistant and a data set. No parameter
	// has them.
	typeDirect  Type = "agent"
	typeDataSet Type = "dataset"
)

// Types are every parameter type.
var Types = []Type{
	TypeChannel, TypeChannels, TypePerson, TypePeople, TypeAddresses, TypeText, TypeWords, TypeTimeOfDay, TypeWeekdays, TypeTimeZone, TypeChoice,
}

// The bounds of parameters and their values.
const (
	maxParameterName = 40
	maxText          = 4000
	maxChoices       = 20
	maxChoiceLen     = 40
	// maxExampleLabel is the longest label of an example where a channel or
	// a person goes, as a workflow takes it.
	maxExampleLabel = 40
	// MaxTargets is how many channels, people or addresses one parameter
	// holds; the policy narrows it (docs/explanation/templates.md, "Policy and limits").
	MaxTargets = 10
	maxWords   = 20
	maxWordLen = 50
)

var (
	parameterName = regexp.MustCompile(`^[a-z][a-zA-Z0-9]*$`)
	timeOfDay     = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
	weekdays      = []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}
)

// parameters checks the list of parameters and each one's example.
func (c *checker) parameters(v any, present bool) []Parameter {
	items, ok := v.([]any)
	if present && (!ok || len(items) > MaxParameters) {
		c.add("/parameters", workflows.CodeList, workflows.Params{"min": 0, "max": MaxParameters})
		return nil
	}
	var out []Parameter
	for i, item := range items {
		path := itemPath("/parameters", i)
		m, ok := item.(map[string]any)
		if !ok {
			c.add(path, workflows.CodeNeeded, nil)
			continue
		}
		p := c.parameter(path, m)
		if p.Name != "" && slices.ContainsFunc(out, func(o Parameter) bool { return o.Name == p.Name }) {
			c.add(path+"/name", CodeDuplicateName, workflows.Params{"name": p.Name})
		}
		out = append(out, p)
	}
	return out
}

// parameter checks one parameter: its name, its type with what the type
// needs, and its example.
func (c *checker) parameter(path string, m map[string]any) Parameter {
	p := Parameter{Example: m["example"]}
	if name, ok := m["name"].(string); ok && len(name) <= maxParameterName && parameterName.MatchString(name) {
		p.Name = name
	} else if has(m, "name") {
		c.add(path+"/name", CodeParameterName, workflows.Params{"max": maxParameterName})
	}
	t, _ := m["type"].(string)
	if slices.Contains(Types, Type(t)) {
		p.Type = Type(t)
	} else if has(m, "type") {
		c.add(path+"/type", workflows.CodeOneOf, workflows.Params{"values": joinTypes(Types)})
	}
	optional := []string{}
	switch p.Type {
	case TypeText:
		optional = []string{"maxLength"}
		p.MaxLength = c.maxLength(path, m)
	case TypeChoice:
		optional = []string{"values"}
		p.Values = c.choices(path, m)
	}
	c.fields(path, m, "a "+string(p.Type)+" parameter", []string{"name", "type", "example"}, optional)
	if p.Type != "" && has(m, "example") {
		c.example(path+"/example", p)
	}
	return p
}

// maxLength is a text parameter's bound, which it needs.
func (c *checker) maxLength(path string, m map[string]any) int {
	n, ok := whole(m["maxLength"])
	if !ok || n < 1 || n > maxText {
		c.add(path+"/maxLength", workflows.CodeNumber, workflows.Params{"min": 1, "max": maxText})
		return 0
	}
	return n
}

// choices are a choice parameter's values, which it needs.
func (c *checker) choices(path string, m map[string]any) []string {
	items, ok := m["values"].([]any)
	if !ok || len(items) < 1 || len(items) > maxChoices {
		c.add(path+"/values", workflows.CodeList, workflows.Params{"min": 1, "max": maxChoices})
		return nil
	}
	var out []string
	for i, item := range items {
		s := c.plain(itemPath(path+"/values", i), item, maxChoiceLen)
		if s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// example checks a parameter's example as written: where a channel, a
// person or an address goes, a neutral label or address, never one of a
// workspace; else a value of its type.
func (c *checker) example(path string, p Parameter) {
	switch p.Type {
	case TypeChannel, TypePerson:
		c.plain(path, p.Example, maxExampleLabel)
	case TypeChannels, TypePeople:
		c.list(path, p.Example, MaxTargets, func(path string, v any) { c.plain(path, v, maxExampleLabel) })
	default:
		c.value(path, p, p.Example)
	}
}

// value checks a value of p's type. Where a channel or a person goes it is
// an id, or an example as Examples makes it. No text may hold two opening
// braces: a value never becomes a reference to a run's data.
func (c *checker) value(path string, p Parameter, v any) {
	switch p.Type {
	case TypeChannel, TypePerson:
		c.target(path, v)
	case TypeChannels:
		c.list(path, v, cmp.Or(c.channels, MaxTargets), c.target)
	case TypePeople:
		c.list(path, v, MaxTargets, c.target)
	case TypeAddresses:
		c.list(path, v, MaxTargets, c.address)
	default:
		c.scalar(path, p, v)
	}
}

// Holds reports whether v is a value of p.
func Holds(p Parameter, v any) bool {
	c := &checker{}
	c.value("", p, v)
	return len(c.problems) == 0
}

// address is a plain email address.
func (c *checker) address(path string, v any) {
	s, ok := v.(string)
	a, err := mail.ParseAddress(s)
	if !ok || err != nil || a.Address != s {
		c.add(path, CodeAddress, nil)
	}
}

// scalar checks a value of a type that names no target.
func (c *checker) scalar(path string, p Parameter, v any) {
	switch p.Type {
	case TypeText:
		c.plain(path, v, p.MaxLength)
	case TypeWords:
		c.list(path, v, maxWords, func(path string, v any) { c.plain(path, v, maxWordLen) })
	case TypeChoice:
		c.oneOf(path, v, p.Values)
	default:
		c.time(path, p.Type, v)
	}
}

// time checks a time of day, weekdays or a time zone.
func (c *checker) time(path string, t Type, v any) {
	s, isText := v.(string)
	switch t {
	case TypeTimeOfDay:
		if !isText || !timeOfDay.MatchString(s) {
			c.add(path, workflows.CodeTimeOfDay, nil)
		}
	case TypeWeekdays:
		c.list(path, v, len(weekdays), func(path string, v any) { c.oneOf(path, v, weekdays) })
	case TypeTimeZone:
		if !isText || s == "" || s == "Local" || zoneInvalid(s) {
			c.add(path, workflows.CodeTimeZone, nil)
		}
	}
}

// target is an id, or an example {"example": "<label>"}.
func (c *checker) target(path string, v any) {
	if label, ok := exampleLabel(v); ok {
		c.plain(path, label, maxExampleLabel)
		return
	}
	s, _ := v.(string)
	if _, err := uuid.Parse(s); err != nil {
		c.add(path, workflows.CodePlainText, workflows.Params{"max": maxExampleLabel})
	}
}

func (c *checker) list(path string, v any, limit int, item func(path string, v any)) {
	items, ok := v.([]any)
	if !ok || len(items) < 1 || len(items) > limit {
		c.add(path, workflows.CodeList, workflows.Params{"min": 1, "max": limit})
		return
	}
	for i, it := range items {
		item(itemPath(path, i), it)
	}
}

func (c *checker) oneOf(path string, v any, values []string) {
	if s, ok := v.(string); !ok || !slices.Contains(values, s) {
		c.add(path, workflows.CodeOneOf, workflows.Params{"values": strings.Join(values, ", ")})
	}
}

func zoneInvalid(name string) bool {
	_, err := time.LoadLocation(name)
	return err != nil
}

// exampleLabel is the label of {"example": "<label>"}.
func exampleLabel(v any) (string, bool) {
	m, ok := v.(map[string]any)
	if !ok || len(m) != 1 {
		return "", false
	}
	label, ok := m["example"].(string)
	return label, ok
}

// Examples are the parameters' example values as Render takes them: an
// example where a channel or a person goes, as a workflow takes one
// ({"example": "<label>"}), the others as written.
func Examples(d Definition) map[string]any {
	out := map[string]any{}
	for _, p := range d.Parameters {
		switch p.Type {
		case TypeChannel, TypePerson:
			out[p.Name] = map[string]any{"example": p.Example}
		case TypeChannels, TypePeople:
			items, _ := p.Example.([]any)
			list := make([]any, len(items))
			for i, label := range items {
				list[i] = map[string]any{"example": label}
			}
			out[p.Name] = list
		default:
			out[p.Name] = p.Example
		}
	}
	return out
}

func joinTypes(types []Type) string {
	s := make([]string, len(types))
	for i, t := range types {
		s[i] = string(t)
	}
	return strings.Join(s, ", ")
}
