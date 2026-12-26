// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package definition is a workflow's definition (docs/explanation/workflows.md, "Definition"):
// the catalog of trigger and step kinds with their fields and results,
// and the check of a definition against it. The kinds are data: the
// contract carries a definition as JSON, and the catalog's JSON Schema is
// what the web editor and an agent read (listWorkflowKinds).
package definition

import (
	"encoding/json/v2"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"uuid"
)

// MaxBytes is the largest definition, as JSON.
const MaxBytes = 256 << 10

// Problem is one thing wrong with a definition, at the JSON pointer of
// its field below the definition (/steps/2/text): its code with the
// values it names, and its English message (NewProblem).
type Problem struct {
	Path    string
	Code    Code
	Params  Params
	Message string
}

// Checked is what a definition names, for the checks that need the
// workspace: each place must be one the owner reads, each person a
// person, each assistant an enabled assistant.
type Checked struct {
	Places     []Named
	People     []Named
	Assistants []Named
	// Workflows are the workflows the start steps start.
	Workflows []Named
	// Tools are the connectors' tools the connector steps call.
	Tools []Tool
	// Inputs are what those steps tell their tools, and the start steps the
	// workflows they start.
	Inputs []Text
	// Unplaced are the place fields left empty, by path: the workflow's own
	// channel there, which a person's workflow does not have.
	Unplaced []string
	// Scoped are the fields set that only one scope of workflow may set
	// (Field.Only).
	Scoped []Scoped
	// AgentSteps are the agent steps, for who pays.
	AgentSteps []AgentStep
	// StepKinds are the steps' kinds with their fields, for the policy.
	StepKinds []StepKind
	// Steps counts the steps, nested ones included, and Intervals are the
	// schedule's shortest and each repeat step's: the policy bounds both.
	Steps     int
	Intervals []Interval
	// URLs are the URLs the steps call and send answers to, for the
	// check of their hosts.
	URLs []URL
	// Branches are the parallel steps' branches, for the policy.
	Branches []Branches
	// Examples are the example values where a target goes.
	Examples []Example
	// DataSets are the data sets the steps fill.
	DataSets []DataSet
	// Documents are the steps that create a document.
	Documents []NewDocument
	// Everywhere says the command works in every channel, which only a
	// workspace workflow's may.
	Everywhere bool
	Problems   []Problem
}

// Example is an example value where a place, a person or an assistant
// goes, with its field and label.
type Example struct {
	Path  string
	Type  FieldType
	Label string
}

// URL is a URL a definition names and the field it is in.
type URL struct {
	Path string
	URL  string
}

// AgentStep is an agent step's id and its agent, zero for one the run gives
// or an example.
type AgentStep struct {
	ID      string
	AgentID uuid.UUID
}

// StepKind is a step's kind and its field.
type StepKind struct {
	Path string
	Kind string
}

// Named is an id a definition names and the field it is in.
type Named struct {
	ID   uuid.UUID
	Path string
}

// named records an id of a target field.
func (c *Checked) named(t FieldType, id uuid.UUID, path string) {
	n := Named{ID: id, Path: path}
	switch t {
	case FieldPlace:
		c.Places = append(c.Places, n)
	case FieldPerson:
		c.People = append(c.People, n)
	case FieldAgent:
		c.Assistants = append(c.Assistants, n)
	case FieldWorkflow:
		c.Workflows = append(c.Workflows, n)
	}
}

// Check parses raw and checks it against the catalog. Every problem is
// reported, not only the first.
func Check(raw []byte) Checked {
	c := &checker{pressable: map[string]bool{}}
	if len(raw) > MaxBytes {
		c.add("", CodeTooLarge, Params{"max": MaxBytes})
		return c.out
	}
	var def map[string]any
	if err := json.Unmarshal(raw, &def); err != nil {
		c.add("", CodeDefinition, nil)
		return c.out
	}
	for name := range def {
		if name != "trigger" && name != "steps" {
			c.add("/"+name, CodeUnknownField, Params{"of": "a definition"})
		}
	}
	trigger := c.trigger(def["trigger"])
	c.steps("/steps", def["steps"], scope{values: trigger})
	c.out.Steps = c.count
	if c.count > MaxSteps {
		c.add("/steps", CodeTooManySteps, Params{"max": MaxSteps})
	}
	return c.out
}

// checker collects the problems and named ids of one definition.
type checker struct {
	out   Checked
	count int
	depth int
	ids   map[string]bool
	// triggerKind is the trigger's, which some steps depend on (a call that
	// sends the trigger's event).
	triggerKind string
	// everywhere is the command trigger's, and pastCalls that a step at the
	// top other than a call came before; answered that a post answers it
	// (everywhere.go).
	everywhere, pastCalls, answered bool
	// joined are the values each parallel step's branches give, by
	// the path of its branches.
	joined map[string]map[string]ValueType
	// pressable are the ids of the post steps with buttons.
	pressable map[string]bool
	// stepAt is the id of the step being checked, "" for none.
	stepAt string
}

func (c *checker) add(path string, code Code, params Params) {
	c.out.Problems = append(c.out.Problems, NewProblem(path, code, params))
}

// node is a trigger or step as parsed: its kind and its other fields.
type node struct {
	path   string
	kind   string
	fields map[string]any
}

// parse reads a node; false when it is no object with a kind.
func (c *checker) parse(path string, v any) (node, bool) {
	m, ok := v.(map[string]any)
	kind, isText := m["kind"].(string)
	if !ok || !isText {
		c.add(path, CodeNode, nil)
		return node{}, false
	}
	fields := maps.Clone(m)
	delete(fields, "kind")
	return node{path: path, kind: kind, fields: fields}, true
}

// trigger checks the trigger and returns the values it gives.
func (c *checker) trigger(v any) map[string]ValueType {
	n, ok := c.parse("/trigger", v)
	if !ok {
		return nil
	}
	k, known := kindOf(Triggers, n.kind)
	if !known {
		c.add(n.path+"/kind", CodeTriggerKind, nil)
		return nil
	}
	c.fields(n, k.Fields, scope{})
	if k.check != nil {
		k.check(n, c)
	}
	c.triggerKind = k.Name
	return Results("trigger.", k)
}

// steps checks a list of steps; each sees the values of the steps before
// it in its list and in the lists around it. It returns what the list's
// steps give.
func (c *checker) steps(path string, v any, outer scope) map[string]ValueType {
	items, ok := v.([]any)
	if !ok || len(items) == 0 {
		c.add(path, CodeSteps, nil)
		return nil
	}
	if c.depth++; c.depth > MaxDepth {
		c.add(path, CodeTooDeep, Params{"max": MaxDepth})
	}
	defer func() { c.depth-- }()
	sc := scope{outer: &outer, values: map[string]ValueType{}}
	for i, item := range items {
		results := c.step(itemPath(path, i), item, sc)
		maps.Copy(sc.values, results)
	}
	return sc.values
}

// step checks one step and returns the values it gives the steps after it.
func (c *checker) step(path string, v any, sc scope) map[string]ValueType {
	c.count++
	n, ok := c.parse(path, v)
	if !ok {
		return nil
	}
	id := c.stepID(n)
	k, known := kindOf(Steps, n.kind)
	if !known {
		c.add(path+"/kind", CodeStepKind, nil)
		return nil
	}
	c.out.StepKinds = append(c.out.StepKinds, StepKind{Path: path + "/kind", Kind: k.Name})
	delete(n.fields, "id")
	c.fields(n, append(slices.Clone(k.Fields), failureFields...), sc)
	c.failure(n)
	c.stepAt = id
	if k.check != nil {
		k.check(n, c)
	}
	c.passed(path, k.Name)
	if k.Name == "agent" {
		c.out.AgentSteps = append(c.out.AgentSteps, agentStep(id, n))
	}
	given := c.joined[path+"/branches"]
	if id == "" {
		return given
	}
	return mergedValues(Results("steps."+id+".", k), given)
}

var stepID = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

// stepID checks that a step has an id of its own in the definition.
func (c *checker) stepID(n node) string {
	id, _ := n.fields["id"].(string)
	switch {
	case !stepID.MatchString(id):
		c.add(n.path+"/id", CodeStepID, nil)
		return ""
	case c.ids[id]:
		c.add(n.path+"/id", CodeDuplicateID, Params{"id": id})
		return ""
	}
	if c.ids == nil {
		c.ids = map[string]bool{}
	}
	c.ids[id] = true
	return id
}

// fields checks n's fields against the kind's: none unknown, the
// required ones there, each value of its type.
func (c *checker) fields(n node, fields []Field, sc scope) {
	for name := range n.fields {
		if !slices.ContainsFunc(fields, func(f Field) bool { return f.Name == name }) {
			c.add(n.path+"/"+name, CodeUnknownField, Params{"of": n.kind})
		}
	}
	for _, f := range fields {
		v, has := n.fields[f.Name]
		switch {
		case has:
			c.checkValue(n.path+"/"+f.Name, f, v, sc)
			if f.Only != "" && v != false {
				c.out.Scoped = append(c.out.Scoped, Scoped{Path: n.path + "/" + f.Name, Only: f.Only})
			}
		case f.Required:
			c.add(n.path+"/"+f.Name, CodeNeeded, nil)
		case f.Name == placeField.Name && f.Type == FieldPlace:
			c.out.Unplaced = append(c.out.Unplaced, n.path+"/"+f.Name)
		}
	}
}

// failure checks that recover goes with onFailure recover.
func (c *checker) failure(n node) {
	_, steps := n.fields["recover"]
	if (n.fields["onFailure"] == "recover") != steps {
		c.add(n.path+"/recover", CodeRecover, nil)
	}
}

// scope is the values a step may read: its list's earlier steps' and
// those around it, and the trigger's.
type scope struct {
	outer  *scope
	values map[string]ValueType
}

func (s scope) lookup(ref string) (ValueType, bool) {
	if t, ok := TypeOf(s.values, ref); ok {
		return t, true
	}
	if s.outer != nil {
		return s.outer.lookup(ref)
	}
	return "", false
}

var referencePattern = regexp.MustCompile(`\{\{\s*([^{}]*?)\s*\}\}`)

// References are the names between double braces in s, as a run
// resolves them (engine.Fill).
func References(s string) []string {
	var out []string
	for _, m := range referencePattern.FindAllStringSubmatch(s, -1) {
		out = append(out, m[1])
	}
	return out
}

// Literals are the parts of s between its references, trimmed.
func Literals(s string) []string {
	parts := referencePattern.Split(s, -1)
	for i, p := range parts {
		parts[i] = strings.TrimSpace(p)
	}
	return slices.DeleteFunc(parts, func(p string) bool { return p == "" })
}

// wholeReference is s's reference when s is one reference and nothing
// else.
func wholeReference(s string) (string, bool) {
	m := referencePattern.FindStringSubmatchIndex(s)
	if m == nil || m[0] != 0 || m[1] != len(s) {
		return "", false
	}
	return s[m[2]:m[3]], true
}

func prefixed(prefix string, results map[string]ValueType) map[string]ValueType {
	out := make(map[string]ValueType, len(results))
	for name, t := range results {
		out[prefix+name] = t
	}
	return out
}

func itemPath(path string, i int) string { return path + "/" + strconv.Itoa(i) }

// mergedValues is a and b in one map.
func mergedValues(a, b map[string]ValueType) map[string]ValueType {
	maps.Copy(a, b)
	return a
}

// Scoped is a field set that only the scope Only may set, by path.
type Scoped struct {
	Path, Only string
}
