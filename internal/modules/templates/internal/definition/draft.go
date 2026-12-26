// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

// A draft: the definition of a template made from what a workspace has
// (docs/explanation/templates.md, "Save a setup as a template"). Each
// channel, person and time becomes a parameter, and no text keeps an id, a
// name or an address of the workspace (cleaning.go).

import (
	"cmp"
	"encoding/json/v2"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// words are what a draft says in one language: its parameters' labels by
// their type and what stands for a person in a text.
type words struct {
	labels  map[Type]string
	someone string
}

var drafting = map[string]words{
	"en": {map[Type]string{
		TypeChannel: "Channel", TypePerson: "Person", TypeTimeOfDay: "Time", TypeWeekdays: "Days", TypeTimeZone: "Time zone",
	}, "someone"},
	"de": {map[Type]string{
		TypeChannel: "Kanal", TypePerson: "Person", TypeTimeOfDay: "Uhrzeit", TypeWeekdays: "Tage", TypeTimeZone: "Zeitzone",
	}, "jemand"},
	"es": {map[Type]string{
		TypeChannel: "Canal", TypePerson: "Persona", TypeTimeOfDay: "Hora", TypeWeekdays: "Días", TypeTimeZone: "Zona horaria",
	}, "alguien"},
}

// parameterNames are what a draft calls its parameters, by their type.
var parameterNames = map[Type]string{
	TypeChannel: "channel", TypePerson: "person", TypeTimeOfDay: "time", TypeWeekdays: "days", TypeTimeZone: "timeZone",
}

// directName is what a draft's workflows call the applier's direct
// conversation with the agent.
const directName = "conversation"

// exampleURL stands for an address a workflow calls.
const exampleURL = "https://example.com/"

// Draft is a definition being made: first what the parts name is told to
// it (Direct, DataSet), then the parts, in any order.
type Draft struct {
	cat   Catalog
	lang  string
	words words
	names Names
	// people are the names of names.People in their words, address finds
	// the workspace's host.
	people  [][]string
	address *regexp.Regexp

	params []map[string]any
	labels map[string]string
	refs   map[string]string // by type and value, the parameter's or part's name
	parts  []map[string]any
	agent  map[string]any
}

// NewDraft is the draft of a template around an agent, in one of
// Languages, whose texts keep none of names.
func NewDraft(cat Catalog, lang string, names Names, displayName, instructions string) *Draft {
	d := &Draft{cat: cat, lang: lang, words: drafting[lang], names: names, labels: map[string]string{}, refs: map[string]string{}}
	d.people, d.address = personNames(names.People, displayName), addressPattern(names.Address)
	d.agent = map[string]any{"kind": KindAgent, "displayName": d.clean(textSlot, displayName)}
	if text := d.clean(textSlot, instructions); strings.TrimSpace(text) != "" {
		d.agent["instructions"] = text
	}
	return d
}

// Direct says that the conversation id is the caller's with the agent.
func (d *Draft) Direct(id string) { d.refs[refKey(TypeChannel, id)] = directName }

// DataSet adds a data set of a channel, which the workflows and documents
// name.
func (d *Draft) DataSet(id, channelID string, set datasets.New) {
	key := refKey(typeDataSet, id)
	if d.refs[key] != "" {
		return
	}
	sets := 0
	for k := range d.refs {
		if strings.HasPrefix(k, string(typeDataSet)) {
			sets++
		}
	}
	name := numbered("dataSet", sets+1)
	d.refs[key] = name
	columns := make([]any, len(set.Columns))
	for i, c := range set.Columns {
		columns[i] = map[string]any{"name": c.Name, "type": string(c.Type)}
	}
	part := map[string]any{
		"kind": KindDataSet, "as": name, "channelId": d.place(channelID), "name": d.clean(textSlot, set.Name), "columns": columns,
	}
	if set.Key != "" {
		part["keyColumn"] = set.Key
	}
	d.parts = append(d.parts, part)
}

// Workflow adds a workflow: a channel's, or with no channelID one of the
// applier's own.
func (d *Draft) Workflow(channelID, name string, def map[string]any) {
	part := map[string]any{"kind": KindWorkflow, "scope": string(workflows.ScopePerson)}
	if channelID != "" {
		part["scope"], part["channelId"] = string(workflows.ScopeChannel), d.place(channelID)
	}
	// Parameters are named in the order of their fields, so that the same
	// setup drafts the same.
	fields := map[string]any{"kind": KindWorkflow, "name": name, "definition": def}
	found := map[string]string{}
	var typed []value
	walkPart("", fields, d.cat, func(path string, s slot, v any) any {
		if _, ok := d.typeOf(s, v); ok {
			typed = append(typed, value{path, s, v})
		}
		return v
	})
	slices.SortFunc(typed, func(a, b value) int { return cmp.Compare(a.path, b.path) })
	for _, v := range typed {
		t, _ := d.typeOf(v.slot, v.v)
		found[v.path] = d.parameter(t, v.v)
	}
	out := walkPart("", fields, d.cat, func(path string, s slot, v any) any {
		if name, ok := found[path]; ok {
			return name
		}
		return d.kept(path, s, v)
	})
	part["name"], part["definition"] = out["name"], out["definition"]
	d.parts = append(d.parts, part)
}

// Skill adds a skill of the agent. A file whose path changes is named by
// its new one in every file's text.
func (d *Draft) Skill(files map[string]string) {
	paths := slices.Sorted(maps.Keys(files))
	changed := d.cleanPaths(paths)
	list := make([]any, 0, len(files))
	for _, from := range paths {
		to := from
		if i := slices.IndexFunc(changed, func(r renamed) bool { return r.from == from }); i >= 0 {
			to = changed[i].to
		}
		list = append(list, map[string]any{"path": to, "content": d.clean(textSlot, withPaths(files[from], changed))})
	}
	d.parts = append(d.parts, map[string]any{"kind": KindSkill, "files": list})
}

// Document adds a document of a channel.
func (d *Draft) Document(channelID, title, markdown string) {
	d.parts = append(d.parts, map[string]any{
		"kind": KindDocument, "channelId": d.place(channelID), "title": d.clean(textSlot, title), "markdown": d.clean(markdownSlot, markdown),
	})
}

// JSON is the draft's definition: the agent, its membership in each
// channel the parts name, then the parts. More parameters than a
// definition may have are a problem.
func (d *Draft) JSON() ([]byte, []Problem) {
	if len(d.params) > MaxParameters {
		return nil, []Problem{NewProblem("/parameters", workflows.CodeList, workflows.Params{"min": 0, "max": MaxParameters})}
	}
	parts := []map[string]any{d.agent}
	for _, p := range d.params {
		if p["type"] == TypeChannel {
			name, _ := p["name"].(string)
			parts = append(parts, map[string]any{"kind": KindMembership, "channelId": paramOf(name)})
		}
	}
	parts = append(parts, d.parts...)
	if slices.ContainsFunc(slices.Collect(maps.Values(d.refs)), func(name string) bool { return name == directName }) {
		d.agent["as"] = directName
	}
	title, _ := d.agent["displayName"].(string)
	if r := []rune(title); len(r) > maxTitle {
		title = strings.TrimSpace(string(r[:maxTitle]))
	}
	def := map[string]any{
		"id": slug(title), "version": 1, "parts": parts,
		"texts": map[string]any{d.lang: map[string]any{"title": title, "summary": title, "parameters": d.labels}},
	}
	if len(d.params) > 0 {
		def["parameters"] = d.params
	}
	raw, err := json.Marshal(def, json.Deterministic(true))
	if err != nil || len(raw) > MaxBytes {
		return nil, []Problem{NewProblem("", workflows.CodeTooLarge, workflows.Params{"max": MaxBytes})}
	}
	return raw, nil
}

// value is a value a walk reached, with its slot.
type value struct {
	path string
	slot slot
	v    any
}

// typeOf is the type of the parameter that takes v's place: none for a
// text, a run's reference and what has no parameter.
func (d *Draft) typeOf(s slot, v any) (Type, bool) {
	text, isText := v.(string)
	if isText && (text == "" || strings.Contains(text, "{{")) || !isText && !slices.Contains(s.accepts, TypeWeekdays) {
		return "", false
	}
	for _, t := range s.accepts {
		if parameterNames[t] != "" || t == typeDataSet {
			return t, true
		}
	}
	return "", false
}

// kept is a value of a workflow that no parameter replaces.
func (d *Draft) kept(path string, s slot, v any) any {
	text, isText := v.(string)
	switch {
	case s.example:
		label, _ := d.agent["displayName"].(string)
		return map[string]any{"example": partLabel(label, "agent")}
	case !isText || strings.HasSuffix(path, "/kind") || strings.HasSuffix(path, "/id"), len(s.accepts) > 0:
		return v
	case s.url:
		return exampleURL
	}
	return d.clean(s, text)
}

// place is the parameter of a channel.
func (d *Draft) place(channelID string) string { return d.parameter(TypeChannel, channelID) }

// parameter is the parameter whose value v is, added when no field before
// had it: a time keeps its value as its example, a channel or a person has
// a neutral label.
func (d *Draft) parameter(t Type, v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	key := refKey(t, strings.Trim(string(raw), `"`))
	if name, ok := d.refs[key]; ok {
		return paramOf(name)
	}
	n := 1
	for _, p := range d.params {
		if p["type"] == t {
			n++
		}
	}
	name, label := numbered(parameterNames[t], n), d.words.labels[t]
	if n > 1 {
		label += " " + strconv.Itoa(n)
	}
	example := v
	if t == TypeChannel || t == TypePerson {
		example = label
	}
	d.refs[key], d.labels[name] = name, label
	d.params = append(d.params, map[string]any{"name": name, "type": t, "example": example})
	return paramOf(name)
}

func refKey(t Type, value string) string { return string(t) + ":" + strings.ToLower(value) }

func paramOf(name string) string { return "{{params." + name + "}}" }

func numbered(name string, n int) string {
	if n == 1 {
		return name
	}
	return name + strconv.Itoa(n)
}

var notSlug = regexp.MustCompile(`[^a-z0-9]+`)

// slug is a definition's id made from its title.
func slug(title string) string {
	s := strings.Trim(notSlug.ReplaceAllString(strings.ToLower(title), "-"), "-")
	if len(s) > maxID {
		s = strings.TrimRight(s[:maxID], "-")
	}
	if !templateID.MatchString(s) {
		return "template"
	}
	return s
}

// NamedIn is what a workflow's definition names of the workspace.
type NamedIn struct {
	Places, DataSets, Agents []string
	// Problems are the fields that name what no template can hold: a
	// message, an entry, a document, a workflow or a connector itself.
	Problems []Problem
}

// NamesOf reads what def names, each once.
func NamesOf(def map[string]any, cat Catalog) NamedIn {
	var out NamedIn
	add := func(list *[]string, id string) {
		if !slices.Contains(*list, id) {
			*list = append(*list, id)
		}
	}
	walkWorkflow("", def, cat, func(path string, s slot, v any) any {
		text, isText := v.(string)
		switch {
		case !isText || strings.Contains(text, "{{"):
		case s.example:
			add(&out.Agents, text)
		case s.target && len(s.accepts) == 0:
			out.Problems = append(out.Problems, NewProblem(path, workflows.CodeReference, nil))
		case s.target && slices.Contains(s.accepts, TypeChannel):
			add(&out.Places, text)
		case s.target && slices.Contains(s.accepts, typeDataSet):
			add(&out.DataSets, text)
		}
		return v
	})
	slices.Sort(out.Places)
	slices.Sort(out.DataSets)
	slices.SortFunc(out.Problems, func(a, b Problem) int { return cmp.Compare(a.Path, b.Path) })
	return out
}
