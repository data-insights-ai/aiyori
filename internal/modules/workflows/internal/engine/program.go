// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package engine reads a checked definition as a run executes it (docs/explanation/workflows.md, "Durable state"): where a run is (a step's path), which step
// comes next, the values between steps, a condition's outcome and when a
// schedule or a wait is due. It holds no state and calls nothing; the
// module's service stores the run and acts.
package engine

import (
	"encoding/json/v2"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// Program is a definition as a run reads it.
type Program struct {
	trigger map[string]any
	steps   []any
}

// Step is one step of a program at its path (/steps/2/then/0).
type Step struct {
	Path   string
	ID     string
	Kind   string
	Fields map[string]any
}

// ErrNoStep is a path that names no step of the program.
var ErrNoStep = errors.New("engine: no step at that path")

// Parse reads a definition the catalog checked (definition.Check).
func Parse(raw []byte) (Program, error) {
	var def struct {
		Trigger map[string]any `json:"trigger"`
		Steps   []any          `json:"steps"`
	}
	if err := json.Unmarshal(raw, &def); err != nil {
		return Program{}, err
	}
	if def.Trigger == nil || len(def.Steps) == 0 {
		return Program{}, errors.New("engine: a definition has a trigger and steps")
	}
	return Program{trigger: def.Trigger, steps: def.Steps}, nil
}

// TriggerKind is the trigger's kind.
func (p Program) TriggerKind() string {
	k, _ := p.trigger["kind"].(string)
	return k
}

// Trigger is the trigger's fields, kind included.
func (p Program) Trigger() map[string]any { return p.trigger }

// First is the path of the first step.
func (p Program) First() string { return "/steps/0" }

// Step returns the step at path.
func (p Program) Step(path string) (Step, error) {
	segs, err := parsePath(path)
	if err != nil {
		return Step{}, err
	}
	node, err := p.node(segs)
	if err != nil {
		return Step{}, err
	}
	id, _ := node["id"].(string)
	kind, _ := node["kind"].(string)
	return Step{Path: path, ID: id, Kind: kind, Fields: node}, nil
}

// Into is the path of the first step of the list field of the step at
// path (then, otherwise, recover), or "" when it has none.
func (p Program) Into(path, list string) string {
	st, err := p.Step(path)
	if err != nil {
		return ""
	}
	if items, _ := st.Fields[list].([]any); len(items) > 0 {
		return path + "/" + list + "/0"
	}
	return ""
}

// Next is the path of the step after the one at path has ended: its
// next sibling, or, at the end of a nested list, the step after the one
// that holds the list, or the repeat step itself after its round (do),
// which decides whether another follows; "" when the run, or the branch of a parallel step
// the path is in (BranchOf), has no step left.
func (p Program) Next(path string) string {
	segs, err := parsePath(path)
	if err != nil {
		return ""
	}
	for len(segs) > 0 {
		last := segs[len(segs)-1]
		parent := segs[:len(segs)-1]
		if last.index+1 < len(p.list(parent, last.list)) {
			return joinPath(append(slices.Clip(parent), segment{list: last.list, index: last.index + 1}))
		}
		if last.list == "steps" && len(parent) > 0 {
			// A branch ends with its last step; the parallel step joins.
			return ""
		}
		if last.list == "do" {
			return joinPath(parent)
		}
		segs = parent
	}
	return ""
}

// segment is one list and index of a path.
type segment struct {
	list  string
	index int
}

// lists are the fields that hold steps, and a parallel step's branches,
// each an object whose steps are a list again
// (/steps/2/branches/1/steps/0).
var lists = map[string]bool{"steps": true, "then": true, "otherwise": true, "recover": true, "branches": true, "do": true}

func parsePath(path string) ([]segment, error) {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if !strings.HasPrefix(path, "/steps/") || len(parts)%2 != 0 {
		return nil, ErrNoStep
	}
	segs := make([]segment, 0, len(parts)/2)
	for i := 0; i < len(parts); i += 2 {
		n, err := strconv.Atoi(parts[i+1])
		if !lists[parts[i]] || err != nil || n < 0 {
			return nil, ErrNoStep
		}
		// steps opens the definition and each branch, and only they.
		afterBranch := i > 0 && parts[i-2] == "branches"
		if (parts[i] == "steps") != (i == 0 || afterBranch) {
			return nil, ErrNoStep
		}
		segs = append(segs, segment{list: parts[i], index: n})
	}
	if segs[len(segs)-1].list == "branches" {
		return nil, ErrNoStep
	}
	return segs, nil
}

func joinPath(segs []segment) string {
	var b strings.Builder
	for _, s := range segs {
		b.WriteString("/" + s.list + "/" + strconv.Itoa(s.index))
	}
	return b.String()
}

// list is the list field of the step at parent (the top list when parent
// is empty).
func (p Program) list(parent []segment, name string) []any {
	if len(parent) == 0 {
		if name != "steps" {
			return nil
		}
		return p.steps
	}
	node, err := p.node(parent)
	if err != nil {
		return nil
	}
	items, _ := node[name].([]any)
	return items
}

func (p Program) node(segs []segment) (map[string]any, error) {
	items := p.steps
	var node map[string]any
	for i, s := range segs {
		if s.index >= len(items) {
			return nil, ErrNoStep
		}
		var ok bool
		if node, ok = items[s.index].(map[string]any); !ok {
			return nil, ErrNoStep
		}
		items, _ = node[segsNext(segs, i)].([]any)
	}
	return node, nil
}

// segsNext is the list the path goes into after segment i, if any.
func segsNext(segs []segment, i int) string {
	if i+1 < len(segs) {
		return segs[i+1].list
	}
	return ""
}

// Within are the ids of the steps in the lists of the step at path, nested
// ones too.
func (p Program) Within(path string) []string {
	st, err := p.Step(path)
	if err != nil {
		return nil
	}
	inner := []any{}
	for name := range lists {
		items, _ := st.Fields[name].([]any)
		inner = append(inner, items...)
	}
	return slices.Sorted(maps.Keys(Program{steps: inner}.StepKinds()))
}

// StepKinds are the kinds of the program's steps by id, nested ones too.
func (p Program) StepKinds() map[string]string {
	out := map[string]string{}
	p.each(func(node map[string]any) {
		id, _ := node["id"].(string)
		kind, _ := node["kind"].(string)
		if id != "" {
			out[id] = kind
		}
	})
	return out
}

// Count counts the program's steps, nested ones too, whose field's text is
// one that names means.
func (p Program) Count(field string, names func(text string) bool) int {
	n := 0
	p.each(func(node map[string]any) {
		if v, _ := node[field].(string); names(v) {
			n++
		}
	})
	return n
}

// each visits the program's steps and branches, nested ones too.
func (p Program) each(visit func(node map[string]any)) {
	var walk func(items []any)
	walk = func(items []any) {
		for _, it := range items {
			node, _ := it.(map[string]any)
			visit(node)
			for name := range lists {
				if inner, ok := node[name].([]any); ok && name != "steps" {
					walk(inner)
				}
			}
			// A branch is no step; its steps are.
			if node["kind"] == nil {
				if inner, ok := node["steps"].([]any); ok {
					walk(inner)
				}
			}
		}
	}
	walk(p.steps)
}
