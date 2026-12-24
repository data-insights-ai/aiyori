// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package marks reads out of a proposed workflow what sends something
// somewhere or acts on something: its URLs and mentions, the places,
// agents, workflows, connectors and data sets it names, and what it tells
// a connector's tool or a workflow it starts (docs/explanation/workflows.md, "Proposed by an
// assistant"). Its person sees which of them they did not write.
package marks

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/foreign"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
)

// Mark is one value of a draft and the field that holds it.
type Mark struct {
	// Value is a URL normalised, a mention's token, <#id> for a place,
	// workflow:id, dataSet:id, connector:id/tool, or an input as written.
	Value string
	Path  string
	// Needs are the words a text must hold to carry the value; none for a
	// URL or a mention, which are compared as foreign.Values finds them.
	Needs []string
}

// Marks are a draft's.
type Marks []Mark

// placePattern is a channel's token in a text.
var placePattern = regexp.MustCompile(`(?i)<#([0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12})>`)

// Place is the token of a place.
func Place(id uuid.UUID) string { return "<#" + id.String() + ">" }

// Of are the marks of a workflow's name, its channel, where every step
// without a place acts (zero for a person's own), and its definition, but
// for what names one of own: the conversation that asked and the agent
// that proposes.
func Of(name string, channelID uuid.UUID, raw []byte, own ...uuid.UUID) Marks {
	c := definition.Check(raw)
	urls := map[string]string{}
	for _, u := range c.URLs {
		urls[u.Path] = u.URL
	}
	var out Marks
	for _, t := range definition.TextsOf(raw) {
		// A URL's field is called whole, whatever would end it in a text.
		if urls[t.Path] == t.Text {
			out.add(foreign.NormalURL(t.Text), t.Path)
			continue
		}
		out.text(t.Path, t.Text)
	}
	out.targets(c)
	for i := range out {
		out[i].Path = "/definition" + out[i].Path
	}
	out.text("/name", name)
	if channelID != (uuid.UUID{}) {
		out.add(Place(channelID), "/channelId", channelID.String())
	}
	mine := make([]string, 0, 2*len(own))
	for _, id := range own {
		mine = append(mine, Place(id), foreign.MentionOf(id))
	}
	return slices.DeleteFunc(out, func(m Mark) bool { return slices.Contains(mine, m.Value) })
}

func (ms *Marks) add(value, path string, needs ...string) {
	*ms = append(*ms, Mark{Value: value, Path: path, Needs: needs})
}

func (ms *Marks) text(path, text string) {
	for _, v := range foreign.Values(text) {
		ms.add(v, path)
	}
	for _, m := range placePattern.FindAllStringSubmatch(text, -1) {
		id := strings.ToLower(m[1])
		ms.add("<#"+id+">", path, id)
	}
}

// targets adds what the definition names by id, and what it tells a
// connector's tool or a workflow it starts.
func (ms *Marks) targets(c definition.Checked) {
	for _, n := range slices.Concat(c.People, c.Assistants) {
		ms.add(foreign.MentionOf(n.ID), n.Path)
	}
	for _, n := range c.Places {
		ms.add(Place(n.ID), n.Path, n.ID.String())
	}
	for _, n := range c.Workflows {
		ms.add("workflow:"+n.ID.String(), n.Path, n.ID.String())
	}
	for _, d := range c.DataSets {
		ms.add("dataSet:"+d.ID.String(), d.Path+"/dataSet", d.ID.String())
	}
	for _, t := range c.Tools {
		id := t.ConnectorID.String()
		ms.add("connector:"+id+"/"+t.Name, t.Path+"/tool", id, t.Name)
	}
	for _, in := range c.Inputs {
		ms.input(in)
	}
}

// input marks what an input holds beside the values a run fills in: a
// tool's recipient or address may look like nothing a text shows (a chat
// system's channel id, a phone number, a host alone), and a started
// workflow may hand its text to one.
func (ms *Marks) input(t definition.Text) {
	whole := strings.TrimSpace(t.Text)
	vs := foreign.Values(whole)
	url := slices.Contains(vs, foreign.NormalURL(whole)) || slices.Contains(vs, "mailto:"+strings.ToLower(whole))
	// Marked as the URL or address it is, but for a fragment, which the
	// comparison of URLs leaves out and a tool may read.
	if url && !strings.Contains(whole, "#") {
		return
	}
	var needs []string
	for _, part := range definition.Literals(whole) {
		if strings.ContainsFunc(part, wordRune) {
			needs = append(needs, part)
		}
	}
	if len(needs) > 0 {
		ms.add(whole, t.Path, needs...)
	}
}

// Values are the distinct values.
func (ms Marks) Values() []string {
	var out []string
	for _, m := range ms {
		if !slices.Contains(out, m.Value) {
			out = append(out, m.Value)
		}
	}
	return out
}

// Paths are the fields that hold each value.
func (ms Marks) Paths() map[string][]string {
	out := map[string][]string{}
	for _, m := range ms {
		if !slices.Contains(out[m.Value], m.Path) {
			out[m.Value] = append(out[m.Value], m.Path)
		}
	}
	return out
}

// Foreign are the values no text of material that trusted trusts carries.
func (ms Marks) Foreign(material []foreign.Material, trusted func(foreign.Material) bool) []foreign.Found {
	var read, words Marks
	needs := map[string][]string{}
	for _, m := range ms {
		if len(m.Needs) == 0 {
			read = append(read, m)
			continue
		}
		words = append(words, m)
		needs[m.Value] = m.Needs
	}
	return append(foreign.FindValues(read.Values(), material, trusted),
		foreign.FindCarried(words.Values(), material, trusted, func(text, value string) bool { return carries(text, needs[value]) })...)
}

// carries says whether text holds each of needs, as whole words.
func carries(text string, needs []string) bool {
	return !slices.ContainsFunc(needs, func(n string) bool { return !holds(text, n) })
}

func holds(text, word string) bool {
	if _, err := uuid.Parse(word); err == nil {
		text = strings.ToLower(text)
	}
	for from := 0; ; {
		i := strings.Index(text[from:], word)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(word)
		before, _ := utf8.DecodeLastRuneInString(text[:start])
		after, size := utf8.DecodeRuneInString(text[end:])
		// A host inside a longer one is another host: "example.com" is not
		// in "example.com.evil.example", though it ends a sentence.
		if after == '.' || after == '-' {
			after, _ = utf8.DecodeRuneInString(text[end+size:])
		}
		if !joins(before) && !wordRune(after) {
			return true
		}
		from = start + 1
	}
}

func joins(r rune) bool { return wordRune(r) || r == '.' || r == '-' || r == '@' }

func wordRune(r rune) bool {
	return r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_')
}
