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
// the engine produced, never text (docs/explanation/workflows.md, "Data fills text, never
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
	FieldAgent       FieldType = "agent"
	FieldComparisons FieldType = "comparisons"
	FieldSteps       FieldType = "steps"
	FieldURL         FieldType = "url"
	FieldFields      FieldType = "fields"
	FieldBranches    FieldType = "branches"
	// A message, an entry and a document are only ever ones the engine
	// produced, a workflow only ever one written in the definition.
	FieldMessage  FieldType = "message"
	FieldEntry    FieldType = "entry"
	FieldDocument FieldType = "document"
	FieldWorkflow FieldType = "workflow"
	// A connector is only ever one written in the definition.
	FieldConnector FieldType = "connector"
	// FieldDataSet names a data set (datasets module) by its id alone, and
	// FieldCells its columns with a text each.
	FieldDataSet FieldType = "dataSet"
	FieldCells   FieldType = "cells"
)

// Field is one field of a kind. Max is a text's length, a list's items or
// a number's largest value; Min a number's smallest or a list's fewest
// items (at least one).
type Field struct {
	Name     string
	Type     FieldType
	Required bool
	Min, Max int
	Values   []string
	Doc      string
	// Only is the one scope of workflow that may set it (a value of
	// workflows.Scope); any when empty.
	Only string
}

// listMin is the fewest items of a list field: its Min, at least one.
func listMin(f Field) int { return max(f.Min, 1) }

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
			c.add(path, CodeBoolean, nil)
		}
	case FieldChoice:
		c.oneOf(path, v, f.Values)
	case FieldPlace, FieldPerson, FieldAgent, FieldWorkflow, FieldConnector, FieldMessage, FieldEntry, FieldDocument:
		c.target(path, f.Type, v, scope)
	case FieldSteps:
		c.steps(path, v, scope)
	case FieldURL:
		c.url(path, v)
	case FieldFields:
		c.pairs(path, v, f.Max, scope)
	case FieldBranches:
		c.branches(path, f, v, scope)
	case FieldDataSet:
		c.dataSet(path, v)
	case FieldCells:
		c.pairs(path, v, f.Max, rowScope(scope))
	default:
		c.checkList(path, f, v, scope)
	}
}

// checkList checks the fields that hold a list or a formatted string.
func (c *checker) checkList(path string, f Field, v any, scope scope) {
	switch f.Type {
	case FieldTimes:
		c.list(path, v, 1, maxTimes, func(p string, item any) { c.format(p, item, timeOfDay, CodeTimeOfDay) })
	case FieldTimeOfDay:
		c.format(path, v, timeOfDay, CodeTimeOfDay)
	case FieldWeekdays:
		c.list(path, v, 1, len(weekdays), func(p string, item any) { c.oneOf(p, item, weekdays) })
	case FieldTimeZone:
		c.zone(path, v)
	case FieldWords:
		c.list(path, v, 1, maxWords, func(p string, item any) { c.plain(p, item, maxWordLen) })
	case FieldPattern:
		c.pattern(path, v)
	case FieldCommand:
		c.format(path, v, command, CodeCommand)
	case FieldLabels:
		c.list(path, v, listMin(f), f.Max, func(p string, item any) { c.plain(p, item, maxLabelLen) })
	case FieldPeople:
		c.list(path, v, listMin(f), f.Max, func(p string, item any) { c.target(p, FieldPerson, item, scope) })
	case FieldComparisons:
		c.list(path, v, listMin(f), f.Max, func(p string, item any) { c.comparison(p, item, scope) })
	}
}

// text is a text of at most max characters whose references name values
// the step may read.
func (c *checker) text(path string, v any, limit int, scope scope) {
	s, ok := v.(string)
	if !ok || s == "" || utf8.RuneCountInString(s) > limit {
		c.add(path, CodeText, Params{"max": limit})
		return
	}
	for _, ref := range References(s) {
		if _, ok := scope.lookup(ref); !ok {
			c.add(path, CodeUnknownReference, Params{"ref": ref})
		}
	}
}

// plain is a text without references, such as a button's label.
func (c *checker) plain(path string, v any, limit int) {
	s, ok := v.(string)
	if !ok || strings.TrimSpace(s) == "" || utf8.RuneCountInString(s) > limit || strings.Contains(s, "{{") {
		c.add(path, CodePlainText, Params{"max": limit})
	}
}

func (c *checker) number(path string, v any, lo, hi int) {
	f, ok := v.(float64)
	if !ok || f != float64(int(f)) || int(f) < lo || int(f) > hi {
		c.add(path, CodeNumber, Params{"min": lo, "max": hi})
	}
}

func (c *checker) oneOf(path string, v any, values []string) {
	s, ok := v.(string)
	for _, want := range values {
		if ok && s == want {
			return
		}
	}
	c.add(path, CodeOneOf, Params{"values": strings.Join(values, ", ")})
}

func (c *checker) format(path string, v any, re *regexp.Regexp, code Code) {
	if s, ok := v.(string); !ok || !re.MatchString(s) {
		c.add(path, code, nil)
	}
}

func (c *checker) zone(path string, v any) {
	s, ok := v.(string)
	if !ok || s == "" || s == "Local" {
		c.add(path, CodeTimeZone, nil)
		return
	}
	if _, err := time.LoadLocation(s); err != nil {
		c.add(path, CodeTimeZone, nil)
	}
}

func (c *checker) pattern(path string, v any) {
	s, ok := v.(string)
	if !ok || s == "" || len(s) > maxPattern {
		c.add(path, CodePatternLength, Params{"max": maxPattern})
		return
	}
	if _, err := regexp.Compile(s); err != nil {
		c.add(path, CodePatternInvalid, Params{"error": err.Error()})
	}
}

// list checks a list's length and each item.
func (c *checker) list(path string, v any, lo, hi int, item func(path string, v any)) {
	items, ok := v.([]any)
	if !ok || len(items) < lo || len(items) > hi {
		c.add(path, CodeList, Params{"min": lo, "max": hi})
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
		c.add(path, CodeComparison, nil)
		return
	}
	for name := range m {
		if name != "value" && name != "op" && name != "operand" {
			c.add(path+"/"+name, CodeUnknownField, Params{"of": "a comparison"})
		}
	}
	c.reference(path+"/value", m["value"], scope)
	c.oneOf(path+"/op", m["op"], []string{"equals", "contains", "greater", "empty"})
	operand, has := m["operand"]
	switch {
	case m["op"] == "empty" && has:
		c.add(path+"/operand", CodeOperandWithEmpty, nil)
	case m["op"] != "empty" && !has:
		c.add(path+"/operand", CodeNeeded, nil)
	case has:
		c.text(path+"/operand", operand, maxOperand, scope)
	}
}

// reference is a field that holds one {{reference}} and nothing else.
func (c *checker) reference(path string, v any, scope scope) {
	s, _ := v.(string)
	ref, whole := wholeReference(s)
	if !whole || len(s) > maxReference {
		c.add(path, CodeReference, nil)
		return
	}
	if _, ok := scope.lookup(ref); !ok {
		c.add(path, CodeUnknownReference, Params{"ref": ref})
	}
}

// targetValues are the values that may fill a target; an agent and a
// workflow are always written in the definition.
var targetValues = map[FieldType]ValueType{
	FieldPlace: ValuePlace, FieldPerson: ValuePerson, FieldMessage: ValueMessage, FieldEntry: ValueEntry,
	FieldDocument: ValueDocument,
}

// given reports whether only the engine names a target of type t.
func given(t FieldType) bool { return t == FieldMessage || t == FieldEntry || t == FieldDocument }

// target is an id written in the definition, or a whole-value reference
// to an id of the field's type the engine produced.
func (c *checker) target(path string, t FieldType, v any, scope scope) {
	if m, isObject := v.(map[string]any); isObject && !given(t) {
		c.example(path, t, m)
		return
	}
	s, ok := v.(string)
	if !ok {
		c.add(path, CodeTargetValue, nil)
		return
	}
	want := targetValues[t]
	if ref, whole := wholeReference(s); whole {
		if got, ok := scope.lookup(ref); !ok || want == "" || got != want {
			c.add(path, CodeTargetReference, Params{"ref": ref, "type": string(t)})
		}
		return
	}
	if given(t) {
		c.add(path, CodeReference, nil)
		return
	}
	id, err := uuid.Parse(s)
	if err != nil {
		c.add(path, CodeTargetID, Params{"type": string(t)})
		return
	}
	c.out.named(t, id, path)
}

// example is a target written as {"example": "<label>"}: a shipped
// template's stand-in for an id its applier gives (docs/explanation/workflows.md, "API and
// MCP"). It is checked for its form only; the service refuses to store
// one.
func (c *checker) example(path string, t FieldType, m map[string]any) {
	label, ok := m["example"].(string)
	if len(m) != 1 || !ok || strings.TrimSpace(label) == "" || utf8.RuneCountInString(label) > maxLabelLen || strings.Contains(label, "{{") {
		c.add(path, CodeExample, Params{"max": maxLabelLen})
		return
	}
	c.out.Examples = append(c.out.Examples, Example{Path: path, Type: t, Label: label})
}
