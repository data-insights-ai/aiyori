// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

import (
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"
)

// FieldType is how a field's value is written and checked.
type FieldType string

// The field types. Place, person, people and assistant name a target:
// an id written in the definition, or a whole-value reference to an id
// the engine produced, never text (ADR 0037, "Data fills text, never
// targets").
const (
	FieldText        FieldType = "text"
	FieldNumber      FieldType = "number"
	FieldBoolean     FieldType = "boolean"
	FieldChoice      FieldType = "choice"
	FieldTimes       FieldType = "times"
	FieldTimeOfDay   FieldType = "timeOfDay"
	FieldWeekdays    FieldType = "weekdays"
	FieldTimeZone    FieldType = "timeZone"
	FieldWords       FieldType = "words"
	FieldPattern     FieldType = "pattern"
	FieldCommand     FieldType = "command"
	FieldLabels      FieldType = "labels"
	FieldPlace       FieldType = "place"
	FieldPerson      FieldType = "person"
	FieldPeople      FieldType = "people"
	FieldAssistant   FieldType = "assistant"
	FieldComparisons FieldType = "comparisons"
	FieldSteps       FieldType = "steps"
)

// Field is one field of a kind. Max is a text's length, a list's items or
// a number's largest value; Min a number's smallest.
type Field struct {
	Name     string
	Type     FieldType
	Required bool
	Min, Max int
	Values   []string
	Doc      string
}

var (
	timeOfDay = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
	command   = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	weekdays  = []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}
)

// The bounds of list items that no kind sets itself.
const (
	maxTimes     = 24
	maxWords     = 20
	maxWordLen   = 50
	maxPattern   = 200
	maxLabelLen  = 40
	maxOperand   = 500
	maxReference = 200
)

// checkValue checks one field's value and records the targets it names.
func (c *checker) checkValue(path string, f Field, v any, scope scope) {
	switch f.Type {
	case FieldText:
		c.text(path, v, f.Max, scope)
	case FieldNumber:
		c.number(path, v, f.Min, f.Max)
	case FieldBoolean:
		if _, ok := v.(bool); !ok {
			c.add(path, "true or false")
		}
	case FieldChoice:
		c.oneOf(path, v, f.Values)
	case FieldPlace, FieldPerson, FieldAssistant:
		c.target(path, f.Type, v, scope)
	case FieldSteps:
		c.steps(path, v, scope)
	default:
		c.checkList(path, f, v, scope)
	}
}

// checkList checks the fields that hold a list or a formatted string.
func (c *checker) checkList(path string, f Field, v any, scope scope) {
	switch f.Type {
	case FieldTimes:
		c.list(path, v, 1, maxTimes, func(p string, item any) { c.format(p, item, timeOfDay, "a time of day, HH:MM") })
	case FieldTimeOfDay:
		c.format(path, v, timeOfDay, "a time of day, HH:MM")
	case FieldWeekdays:
		c.list(path, v, 1, len(weekdays), func(p string, item any) { c.oneOf(p, item, weekdays) })
	case FieldTimeZone:
		c.zone(path, v)
	case FieldWords:
		c.list(path, v, 1, maxWords, func(p string, item any) { c.plain(p, item, maxWordLen) })
	case FieldPattern:
		c.pattern(path, v)
	case FieldCommand:
		c.format(path, v, command, "a lowercase command name without the slash")
	case FieldLabels:
		c.list(path, v, 1, f.Max, func(p string, item any) { c.plain(p, item, maxLabelLen) })
	case FieldPeople:
		c.list(path, v, 1, f.Max, func(p string, item any) { c.target(p, FieldPerson, item, scope) })
	case FieldComparisons:
		c.list(path, v, 1, f.Max, func(p string, item any) { c.comparison(p, item, scope) })
	}
}

// text is a text of at most max characters whose references name values
// the step may read.
func (c *checker) text(path string, v any, limit int, scope scope) {
	s, ok := v.(string)
	if !ok || s == "" || utf8.RuneCountInString(s) > limit {
		c.addf(path, "a text of 1 to %d characters", limit)
		return
	}
	for _, ref := range references(s) {
		if _, ok := scope.lookup(ref); !ok {
			c.addf(path, "names {{%s}}, which the trigger or an earlier step does not give", ref)
		}
	}
}

// plain is a text without references, such as a button's label.
func (c *checker) plain(path string, v any, limit int) {
	s, ok := v.(string)
	if !ok || strings.TrimSpace(s) == "" || utf8.RuneCountInString(s) > limit || strings.Contains(s, "{{") {
		c.addf(path, "a text of 1 to %d characters without {{", limit)
	}
}

func (c *checker) number(path string, v any, lo, hi int) {
	f, ok := v.(float64)
	if !ok || f != float64(int(f)) || int(f) < lo || int(f) > hi {
		c.addf(path, "a whole number from %d to %d", lo, hi)
	}
}

func (c *checker) oneOf(path string, v any, values []string) {
	s, ok := v.(string)
	for _, want := range values {
		if ok && s == want {
			return
		}
	}
	c.addf(path, "one of %s", strings.Join(values, ", "))
}

func (c *checker) format(path string, v any, re *regexp.Regexp, want string) {
	if s, ok := v.(string); !ok || !re.MatchString(s) {
		c.add(path, want)
	}
}

func (c *checker) zone(path string, v any) {
	s, ok := v.(string)
	if !ok || s == "" || s == "Local" {
		c.add(path, "an IANA time zone, such as Europe/Vienna")
		return
	}
	if _, err := time.LoadLocation(s); err != nil {
		c.add(path, "an IANA time zone, such as Europe/Vienna")
	}
}

func (c *checker) pattern(path string, v any) {
	s, ok := v.(string)
	if !ok || s == "" || len(s) > maxPattern {
		c.addf(path, "an RE2 pattern of at most %d bytes", maxPattern)
		return
	}
	if _, err := regexp.Compile(s); err != nil {
		c.add(path, "an RE2 pattern: "+err.Error())
	}
}

// list checks a list's length and each item.
func (c *checker) list(path string, v any, lo, hi int, item func(path string, v any)) {
	items, ok := v.([]any)
	if !ok || len(items) < lo || len(items) > hi {
		c.addf(path, "a list of %d to %d items", lo, hi)
		return
	}
	for i, it := range items {
		item(itemPath(path, i), it)
	}
}

// comparison is {value, op, operand}: value is a reference, operand a
// text; empty takes no operand.
func (c *checker) comparison(path string, v any, scope scope) {
	m, ok := v.(map[string]any)
	if !ok {
		c.add(path, "an object with value, op and operand")
		return
	}
	for name := range m {
		if name != "value" && name != "op" && name != "operand" {
			c.add(path+"/"+name, "is no field of a comparison")
		}
	}
	c.reference(path+"/value", m["value"], scope)
	c.oneOf(path+"/op", m["op"], []string{"equals", "contains", "greater", "empty"})
	operand, has := m["operand"]
	switch {
	case m["op"] == "empty" && has:
		c.add(path+"/operand", "empty compares with nothing")
	case m["op"] != "empty" && !has:
		c.add(path+"/operand", "is needed")
	case has:
		c.text(path+"/operand", operand, maxOperand, scope)
	}
}

// reference is a field that holds one {{reference}} and nothing else.
func (c *checker) reference(path string, v any, scope scope) {
	s, _ := v.(string)
	ref, whole := wholeReference(s)
	if !whole || len(s) > maxReference {
		c.add(path, "one {{reference}} to a value of the trigger or an earlier step")
		return
	}
	if _, ok := scope.lookup(ref); !ok {
		c.addf(path, "names {{%s}}, which the trigger or an earlier step does not give", ref)
	}
}

// target is an id written in the definition, or a whole-value reference
// to an id of the field's type the engine produced.
func (c *checker) target(path string, t FieldType, v any, scope scope) {
	if m, isObject := v.(map[string]any); isObject {
		c.example(path, t, m)
		return
	}
	s, ok := v.(string)
	if !ok {
		c.add(path, "an id or a {{reference}}")
		return
	}
	want := map[FieldType]ValueType{FieldPlace: ValuePlace, FieldPerson: ValuePerson, FieldAssistant: ValuePerson}[t]
	if ref, whole := wholeReference(s); whole {
		if got, ok := scope.lookup(ref); !ok || got != want || t == FieldAssistant {
			c.addf(path, "names {{%s}}, which is no %s the engine produced", ref, t)
		}
		return
	}
	id, err := uuid.Parse(s)
	if err != nil {
		c.addf(path, "the id of a %s, or a {{reference}} to one", t)
		return
	}
	c.out.named(t, id, path)
}

// example is a target written as {"example": "<label>"}: a shipped
// template's stand-in for an id its applier gives (ADR 0037, "API and
// MCP"). It is checked for its form only; the service refuses to store
// one.
func (c *checker) example(path string, t FieldType, m map[string]any) {
	label, ok := m["example"].(string)
	if len(m) != 1 || !ok || strings.TrimSpace(label) == "" || utf8.RuneCountInString(label) > maxLabelLen || strings.Contains(label, "{{") {
		c.addf(path, `an id, a {{reference}} or {"example": "<label>"} of 1 to %d characters`, maxLabelLen)
		return
	}
	c.out.Examples = append(c.out.Examples, Example{Path: path, Type: t, Label: label})
}
