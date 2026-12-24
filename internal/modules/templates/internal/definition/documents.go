// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

// The parts of a dashboard and of any other template with a document: a
// data set, which a workflow part's dataset steps fill and a document's
// live blocks show by its name ({{params.<as>}}), and a document.

import (
	"context"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// DataSets checks a data set part as createDataSet does; the zero channel
// is one that is not there yet.
type DataSets interface {
	Check(ctx context.Context, channelID uuid.UUID, in datasets.New) error
}

// Documents checks a document part as createDocument does; without a
// channel it checks the title and the text.
type Documents interface {
	CheckDocument(ctx context.Context, in documents.NewDocument) error
}

// markdownSlot is a document's text: a parameter goes in as text, a
// channel or a data set as its id, for a live block's link.
var markdownSlot = slot{text: true, ids: true}

// dataSet checks a data set part's columns for their form; their names
// and types are datasets' to check (CheckParts).
func (c *checker) dataSet(path string, m map[string]any) {
	c.list(path+"/columns", m["columns"], datasets.MaxColumns, func(path string, v any) {
		column, ok := v.(map[string]any)
		if !ok {
			c.add(path, workflows.CodeNeeded, nil)
			return
		}
		c.fields(path, column, "a column", []string{"name", "type"}, nil)
	})
}

// document checks that a document part is either a new document, by its
// title, or a section of the channel's.
func (c *checker) document(path string, m map[string]any) {
	section, isText := m["section"].(string)
	switch {
	case has(m, "title") == has(m, "section"):
		c.add(path, CodeTitleOrSection, nil)
	case has(m, "section"):
		names := make([]string, 0, len(documents.Sections()))
		for _, s := range documents.Sections() {
			names = append(names, string(s))
		}
		if !isText {
			section = ""
		}
		c.oneOf(path+"/section", section, names)
	}
}

// DataSetOf is the data set a rendered part creates: everyone who reads
// the channel reads it.
func DataSetOf(fields map[string]any) datasets.New {
	in := datasets.New{Audience: datasets.AudienceChannel}
	in.Name, _ = fields["name"].(string)
	in.Key, _ = fields["keyColumn"].(string)
	items, _ := fields["columns"].([]any)
	for _, item := range items {
		m, _ := item.(map[string]any)
		name, _ := m["name"].(string)
		typ, _ := m["type"].(string)
		in.Columns = append(in.Columns, datasets.Column{Name: name, Type: datasets.Type(typ)})
	}
	return in
}

// DocumentOf is the document a rendered part creates, or the text for a
// section, which titles it only for its check.
func DocumentOf(fields map[string]any) (documents.NewDocument, documents.Section) {
	var in documents.NewDocument
	in.Title, _ = fields["title"].(string)
	in.Markdown, _ = fields["markdown"].(string)
	section, _ := fields["section"].(string)
	if section != "" {
		in.Title = section
	}
	return in, documents.Section(section)
}

// Fills reports whether a workflow part's definition fills a data set:
// applying creates it disabled, until a person checked what it writes and
// who reads it.
func Fills(fields map[string]any) bool {
	fills := false
	eachFill(fields["definition"], "", func(string, map[string]any) { fills = true })
	return fills
}

// eachFill calls f with each dataset step in v, a workflow's definition or
// any part of it, and its path.
func eachFill(v any, path string, f func(path string, step map[string]any)) {
	switch x := v.(type) {
	case map[string]any:
		if x["kind"] == "dataset" {
			f(path, x)
		}
		for _, name := range sortedKeys(x) {
			eachFill(x[name], path+"/"+name, f)
		}
	case []any:
		for i, item := range x {
			eachFill(item, itemPath(path, i), f)
		}
	}
}

// fillProblems are the cells of d's workflow parts that name no column of
// the data set part they fill, and those that leave out its key: the data
// set does not exist while the workflow is checked, so workflows cannot
// tell.
func fillProblems(d []map[string]any) []Problem {
	sets := map[string]datasets.New{}
	for _, m := range d {
		if as, _ := m["as"].(string); m["kind"] == KindDataSet {
			sets[as] = DataSetOf(m)
		}
	}
	var out []Problem
	for i, m := range d {
		eachFill(m["definition"], itemPath("/parts", i)+"/definition", func(path string, step map[string]any) {
			ref, _ := step["dataSet"].(string)
			name := wholeParam.FindStringSubmatch(ref)
			cells, _ := step["cells"].(map[string]any)
			if name == nil || cells == nil {
				return // a problem already, or no data set part
			}
			if set, ok := sets[name[1]]; ok {
				out = append(out, cellProblems(path+"/cells/", cells, set)...)
			}
		})
	}
	return out
}

// cellProblems are the cells that name no column of set, and its key
// where they leave it out.
func cellProblems(path string, cells map[string]any, set datasets.New) []Problem {
	var out []Problem
	for _, column := range sortedKeys(cells) {
		if !slices.ContainsFunc(set.Columns, func(c datasets.Column) bool { return c.Name == column }) {
			out = append(out, NewProblem(path+column, CodeUnknownColumn, workflows.Params{"name": column}))
		}
	}
	if set.Key != "" && !has(cells, set.Key) {
		out = append(out, NewProblem(path+set.Key, workflows.CodeNeeded, nil))
	}
	return out
}

// textIDs are values with an id in the place of every example, which is
// how a document's text is checked before what it shows exists.
func textIDs(values map[string]any) map[string]any {
	out := make(map[string]any, len(values))
	for name, v := range values {
		if _, example := v.(map[string]any); example {
			v = uuid.UUID{}.String()
		}
		out[name] = v
	}
	return out
}

// ownerProblems are what the owner of a data set or a document refuses of
// a rendered part.
func ownerProblems(ctx context.Context, path string, p Part, o Owners) ([]Problem, error) {
	var err error
	owner := "documents"
	if p.Kind == KindDataSet {
		owner = "datasets"
		err = o.DataSets.Check(ctx, uuid.UUID{}, DataSetOf(p.Fields))
	} else {
		in, _ := DocumentOf(p.Fields)
		if strings.TrimSpace(in.Markdown) == "" {
			return []Problem{NewProblem(path+"/markdown", workflows.CodeNeeded, nil)}, nil
		}
		err = o.Documents.CheckDocument(ctx, in)
	}
	return refusedInput(path, owner, err)
}
