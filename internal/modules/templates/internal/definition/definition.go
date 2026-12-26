// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package definition is a template's definition (docs/explanation/templates.md, "Definition"):
// its texts per language, its parameters and its parts, the check of a
// definition, and the rendering of its parts with the parameters' values.
// A definition is JSON; a shipped one is written in YAML and read as JSON.
package definition

import (
	"encoding/json/v2"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// The bounds of a definition. The policy narrows the size and the parts
// (docs/explanation/templates.md, "Policy and limits"); these are the release's own.
const (
	MaxBytes      = 256 << 10
	MaxParts      = 30
	MaxParameters = 30
	maxID         = 64
	maxTitle      = 80
	maxSummary    = 500
	maxLabel      = 80
	maxVersion    = 1<<31 - 1
)

// Languages are the languages a definition's texts may be in; a shipped
// one has all of them.
var Languages = []string{"en", "de", "es"}

// Texts are a definition's texts in one language: its title, summary and
// each parameter's label, by the parameter's name.
type Texts struct {
	Title      string            `json:"title"`
	Summary    string            `json:"summary"`
	Parameters map[string]string `json:"parameters"`
}

// Definition is a checked definition. Parts are as written, JSON for
// Render; JSON is the whole definition.
type Definition struct {
	ID         string
	Version    int
	Texts      map[string]Texts
	Parameters []Parameter
	Parts      []map[string]any
	JSON       []byte
	// MaxChannels narrows how many channels a channels parameter takes when
	// the definition is rendered (the policy); 0 leaves MaxTargets.
	MaxChannels int
}

// Parameter is a parameter by its name, its type, the bounds of a text
// or the values of a choice, and its example value as written.
type Parameter struct {
	Name      string
	Type      Type
	MaxLength int
	Values    []string
	Example   any
}

var templateID = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)

// Check parses raw and checks it against the format and the catalog of
// workflow kinds, without the owners' checks (CheckParts). Every problem
// is reported; the definition is complete only without one.
func Check(raw []byte, cat Catalog) (Definition, []Problem) {
	c := &checker{cat: cat}
	if len(raw) > MaxBytes {
		c.add("", workflows.CodeTooLarge, workflows.Params{"max": MaxBytes})
		return Definition{}, c.problems
	}
	var def map[string]any
	if err := json.Unmarshal(raw, &def); err != nil || def == nil {
		c.add("", workflows.CodeNeeded, nil)
		return Definition{}, c.problems
	}
	if place, bad := unstorable(def); bad {
		c.add(pathOf(place), CodeRefused, workflows.Params{"owner": "templates", "error": "holds the character U+0000"})
		return Definition{}, c.problems
	}
	d := Definition{JSON: raw}
	c.fields("", def, "a definition", []string{"id", "version", "texts", "parts"}, []string{"parameters"})
	d.ID, d.Version = c.head(def)
	d.Parameters = c.parameters(def["parameters"], has(def, "parameters"))
	d.Texts = c.texts(def["texts"], has(def, "texts"), d.Parameters)
	d.Parts = c.parts(def["parts"], has(def, "parts"), d.Parameters)
	for i, p := range d.Parameters {
		if !c.used[p.Name] {
			c.add(itemPath("/parameters", i), CodeUnusedParameter, nil)
		}
	}
	if len(c.problems) == 0 {
		c.problems = fillProblems(d.Parts)
		c.examples(d)
	}
	return d, c.problems
}

// head are a definition's id and version.
func (c *checker) head(def map[string]any) (id string, version int) {
	id, ok := def["id"].(string)
	if has(def, "id") && (!ok || len(id) > maxID || !templateID.MatchString(id)) {
		c.add("/id", CodeTemplateID, workflows.Params{"max": maxID})
		id = ""
	}
	version, ok = whole(def["version"])
	if has(def, "version") && (!ok || version < 1 || version > maxVersion) {
		c.add("/version", workflows.CodeNumber, workflows.Params{"min": 1, "max": maxVersion})
		version = 0
	}
	return id, version
}

// maxPath is how much of the place of a refused character is said: a field
// name is as long as whoever sent it likes.
const maxPath = 200

// unstorable is where v first has a NUL character, which JSON has and the
// database's jsonb does not, the innermost segment first. It stops there
// and builds no path before: v is nested as deep and as wide as its size
// lets it be.
func unstorable(v any) (place []string, found bool) {
	const nul = "\x00"
	switch v := v.(type) {
	case string:
		return nil, strings.Contains(v, nul)
	case []any:
		for i, one := range v {
			if in, bad := unstorable(one); bad {
				return append(in, strconv.Itoa(i)), true
			}
		}
	case map[string]any:
		for _, name := range sortedKeys(v) {
			if strings.Contains(name, nul) {
				return nil, true
			}
			if in, bad := unstorable(v[name]); bad {
				return append(in, name), true
			}
		}
	}
	return nil, false
}

// pathOf is the place of unstorable as a problem says it.
func pathOf(place []string) string {
	var b strings.Builder
	for _, segment := range slices.Backward(place) {
		if b.Len()+len(segment) > maxPath {
			break
		}
		b.WriteString("/" + segment)
	}
	return b.String()
}

// examples renders d with its examples, which are checked already: what
// rendering still refuses is an example whose braces join the text
// around it into a reference.
func (c *checker) examples(d Definition) {
	_, problems := Render(d, Examples(d), c.cat)
	for _, p := range problems {
		// A problem of the whole render, its size, stays at the definition.
		if i := slices.IndexFunc(d.Parameters, func(q Parameter) bool { return "/"+q.Name == p.Path }); i >= 0 {
			p.Path = itemPath("/parameters", i) + "/example"
		}
		c.problems = append(c.problems, p)
	}
}

// checker collects the problems of one definition and the parameters its
// parts use.
type checker struct {
	cat      Catalog
	channels int // Definition.MaxChannels
	problems []Problem
	used     map[string]bool
	// rendered is the size of the fields rendered so far, bound by
	// MaxBytes; tooLarge reports passing it once; sizes are the values'
	// sizes as JSON.
	rendered int
	tooLarge bool
	sizes    map[string]int
}

func (c *checker) add(path string, code workflows.Code, params workflows.Params) {
	c.problems = append(c.problems, NewProblem(path, code, params))
}

// fields reports a missing required field and a field that is neither
// required nor optional; of names the object in the message.
func (c *checker) fields(path string, m map[string]any, of string, required, optional []string) {
	for _, name := range required {
		if _, ok := m[name]; !ok {
			c.add(path+"/"+name, workflows.CodeNeeded, nil)
		}
	}
	for _, name := range sortedKeys(m) {
		if !slices.Contains(required, name) && !slices.Contains(optional, name) {
			c.add(path+"/"+name, workflows.CodeUnknownField, workflows.Params{"of": of})
		}
	}
}

// texts checks the texts per language: at least one language, each with
// its title, summary and a label for every parameter.
func (c *checker) texts(v any, present bool, params []Parameter) map[string]Texts {
	m, ok := v.(map[string]any)
	languages := workflows.Params{"languages": strings.Join(Languages, ", ")}
	if present && len(m) == 0 {
		c.add("/texts", CodeLanguages, languages)
	}
	if !ok {
		return nil
	}
	out := map[string]Texts{}
	for _, lang := range sortedKeys(m) {
		path := "/texts/" + lang
		if !slices.Contains(Languages, lang) {
			c.add(path, CodeLanguages, languages)
			continue
		}
		t, ok := m[lang].(map[string]any)
		if !ok {
			c.add(path, workflows.CodeNeeded, nil)
			continue
		}
		out[lang] = c.language(path, t, params)
	}
	return out
}

// language checks the texts of one language.
func (c *checker) language(path string, t map[string]any, params []Parameter) Texts {
	c.fields(path, t, "a language's texts", []string{"title", "summary"}, []string{"parameters"})
	texts := Texts{Parameters: map[string]string{}}
	if has(t, "title") {
		texts.Title = c.plain(path+"/title", t["title"], maxTitle)
	}
	if has(t, "summary") {
		texts.Summary = c.plain(path+"/summary", t["summary"], maxSummary)
	}
	labels, isMap := t["parameters"].(map[string]any)
	if has(t, "parameters") && !isMap {
		c.add(path+"/parameters", workflows.CodeNeeded, nil)
	}
	for _, p := range params {
		if _, ok := labels[p.Name]; !ok {
			c.add(path+"/parameters/"+p.Name, workflows.CodeNeeded, nil)
			continue
		}
		texts.Parameters[p.Name] = c.plain(path+"/parameters/"+p.Name, labels[p.Name], maxLabel)
	}
	for _, name := range sortedKeys(labels) {
		if !slices.ContainsFunc(params, func(p Parameter) bool { return p.Name == name }) {
			c.add(path+"/parameters/"+name, CodeUnknownParameter, workflows.Params{"name": name})
		}
	}
	return texts
}

// plain is a text of 1 to limit characters without {{, which no reference
// may ever fill.
func (c *checker) plain(path string, v any, limit int) string {
	s, ok := v.(string)
	if !ok || strings.TrimSpace(s) == "" || utf8.RuneCountInString(s) > limit || strings.Contains(s, "{{") {
		c.add(path, workflows.CodePlainText, workflows.Params{"max": limit})
		return ""
	}
	return s
}

// has says whether m holds name, even as null.
func has(m map[string]any, name string) bool {
	_, ok := m[name]
	return ok
}

// whole is v as a whole number, as JSON gives it.
func whole(v any) (int, bool) {
	f, ok := v.(float64)
	if !ok || f != float64(int(f)) {
		return 0, false
	}
	return int(f), true
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func itemPath(path string, i int) string { return path + "/" + strconv.Itoa(i) }
