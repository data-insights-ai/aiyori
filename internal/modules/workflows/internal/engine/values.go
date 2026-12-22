// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package engine

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Resolve gives the value a reference names (trigger.author,
// steps.ask.action) as text; ok is false for one the run has not got (a
// step that did not run, a message that was deleted). A message's text is
// read when it is used, never copied into the run (docs/explanation/workflows.md, "Messages
// are read, not copied"), so Resolve may read.
type Resolve func(ref string) (value string, ok bool, err error)

var reference = regexp.MustCompile(`\{\{\s*([^{}]*?)\s*\}\}`)

// Fill replaces each reference of text with its value; one the run has
// not got becomes empty. Data fills text only: no value ever names a
// target (docs/explanation/workflows.md, "Data fills text, never targets").
func Fill(text string, resolve Resolve) (string, error) {
	var failed error
	out := reference.ReplaceAllStringFunc(text, func(m string) string {
		if failed != nil {
			return ""
		}
		v, ok, err := resolve(reference.FindStringSubmatch(m)[1])
		if err != nil {
			failed = err
		}
		if !ok {
			return ""
		}
		return v
	})
	return out, failed
}

// Holds evaluates a condition step's comparisons: all of them, or any
// with match any (ADR 0037: equals, contains, greater, empty).
func Holds(fields map[string]any, resolve Resolve) (bool, error) {
	items, _ := fields["comparisons"].([]any)
	anyOf := fields["match"] == "any"
	for _, item := range items {
		c, _ := item.(map[string]any)
		ok, err := compare(c, resolve)
		if err != nil {
			return false, err
		}
		if ok == anyOf {
			return ok, nil
		}
	}
	return !anyOf, nil
}

func compare(c map[string]any, resolve Resolve) (bool, error) {
	ref, _ := c["value"].(string)
	m := reference.FindStringSubmatch(ref)
	if m == nil {
		return false, fmt.Errorf("engine: a comparison's value is no reference: %q", ref)
	}
	value, has, err := resolve(m[1])
	if err != nil {
		return false, err
	}
	op, _ := c["op"].(string)
	if op == "empty" {
		return !has || strings.TrimSpace(value) == "", nil
	}
	raw, _ := c["operand"].(string)
	operand, err := Fill(raw, resolve)
	if err != nil || !has {
		return false, err
	}
	switch op {
	case "equals":
		return strings.EqualFold(strings.TrimSpace(value), strings.TrimSpace(operand)), nil
	case "contains":
		return strings.Contains(strings.ToLower(value), strings.ToLower(operand)), nil
	case "greater":
		return greater(strings.TrimSpace(value), strings.TrimSpace(operand)), nil
	}
	return false, fmt.Errorf("engine: no comparison %q", op)
}

// greater compares numbers as numbers, times as times and anything else
// as text.
func greater(a, b string) bool {
	x, errX := strconv.ParseFloat(a, 64)
	y, errY := strconv.ParseFloat(b, 64)
	if errX == nil && errY == nil {
		return x > y
	}
	t, errT := time.Parse(time.RFC3339, a)
	u, errU := time.Parse(time.RFC3339, b)
	if errT == nil && errU == nil {
		return t.After(u)
	}
	return a > b
}
