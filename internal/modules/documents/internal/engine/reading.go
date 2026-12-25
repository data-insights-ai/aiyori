// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package engine

import (
	"encoding/json/v2"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/ast"
	extended "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/util"

	gfm "github.com/data-insights-ai/aiyori/internal/chat/markdown"
)

// Parameters are a live block's parameters by the query of its link, typed
// as the kind takes them.
type Parameters func(kind string, query url.Values) map[string]any

// unheld takes out what no text of a document holds: NUL, which Markdown
// reads as U+FFFD, and the carriage returns of line ends.
var unheld = strings.NewReplacer("\r", "", "\x00", "\uFFFD")

// Written reads Markdown as Doc.Markdown writes it and as a message has it
// (GitHub Flavored): what a document cannot hold becomes its text. The zero
// Doc for a text of nothing.
func Written(text string, parameters Parameters) (Doc, error) {
	src := []byte(unheld.Replace(strings.ToValidUTF8(text, "\uFFFD")))
	doc, err := gfm.Read(src)
	if err != nil {
		return Doc{}, refuse("Markdown with too much markup in one place")
	}
	r := &reader{src: src, parameters: parameters, tasks: map[*ast.List]bool{}}
	blocks := r.blocks(doc)
	if len(blocks) == 0 {
		return Doc{}, nil
	}
	raw, err := json.Marshal(tree{"type": "doc", "content": blocks})
	if err != nil {
		return Doc{}, refuse("Markdown nested too deep") // all else in it can be written
	}
	if err := shape(raw); err != nil {
		return Doc{}, err
	}
	d, err := schema.ParseDoc(raw)
	if err != nil {
		return Doc{}, refuse("Markdown a document cannot hold")
	}
	return Doc{node: d}, nil
}

// tree is a node as the editor writes it.
type tree = map[string]any

func block(kind string, attributes tree, content []tree) tree {
	out := tree{"type": kind}
	if attributes != nil {
		out["attrs"] = attributes
	}
	if len(content) > 0 {
		out["content"] = content
	}
	return out
}

type reader struct {
	src        []byte
	parameters Parameters
	// tasks are the lists asked for so far (ofTasks).
	tasks map[*ast.List]bool
}

func (r *reader) blocks(parent ast.Node) []tree {
	var out []tree
	for n := parent.FirstChild(); n != nil; n = n.NextSibling() {
		out = append(out, r.block(n)...)
	}
	return out
}

func (r *reader) block(n ast.Node) []tree {
	switch n := n.(type) {
	case *ast.Paragraph, *ast.TextBlock:
		if live := r.liveBlock(n); live != nil {
			return []tree{live}
		}
		return r.paragraph(r.inline(n))
	case *ast.Heading:
		return []tree{block("heading", tree{"level": min(n.Level, 3)}, r.inline(n))}
	case *ast.Blockquote:
		return []tree{r.quote(n)}
	case *ast.List:
		return []tree{r.list(n)}
	case *ast.ThematicBreak:
		return []tree{block("horizontalRule", nil, nil)}
	case *ast.FencedCodeBlock:
		attributes := tree{}
		if l := string(n.Language(r.src)); language.MatchString(l) {
			attributes["language"] = l
		}
		return []tree{block("codeBlock", attributes, plainText(r.lines(n)))}
	case *ast.CodeBlock:
		return []tree{block("codeBlock", nil, plainText(r.lines(n)))}
	case *ast.HTMLBlock:
		raw := r.lines(n)
		if n.HasClosure() {
			raw += "\n" + string(n.ClosureLine.Value(r.src))
		}
		return r.paragraph(broken(strings.TrimSpace(raw)))
	case *extended.Table:
		return []tree{r.table(n)}
	case *extended.FootnoteList:
		return r.blocks(n)
	case *extended.Footnote:
		return r.footnote(n)
	}
	return r.blocks(n)
}

func (r *reader) footnote(n *extended.Footnote) []tree {
	out := r.blocks(n)
	if len(out) > 0 && out[0]["type"] == "paragraph" {
		content, _ := out[0]["content"].([]tree)
		out[0]["content"] = append(plainText("["+strconv.Itoa(n.Index)+"] "), content...)
	}
	return out
}

func (r *reader) paragraph(content []tree) []tree {
	if len(content) == 0 {
		return nil
	}
	return []tree{block("paragraph", nil, content)}
}

func (r *reader) lines(n ast.Node) string {
	return strings.TrimSuffix(string(n.Lines().Value(r.src)), "\n")
}

func plainText(s string) []tree {
	if s == "" {
		return nil
	}
	return []tree{{"type": "text", "text": s}}
}

// broken is text with its line ends as breaks.
func broken(s string) []tree {
	var out []tree
	for i, line := range strings.Split(s, "\n") {
		if i > 0 {
			out = append(out, block("hardBreak", nil, nil))
		}
		out = append(out, plainText(line)...)
	}
	return out
}

// filled is content with an empty paragraph where a node needs a block.
func filled(content []tree) []tree {
	if len(content) == 0 {
		return []tree{block("paragraph", nil, nil)}
	}
	return content
}

var (
	calloutLine = regexp.MustCompile(`^\[!([A-Za-z]+)\]$`)
	// calloutKinds are the kinds of others who write callouts so (GitHub's).
	calloutKinds = map[string]string{
		"info": "info", "success": "success", "warning": "warning", "danger": "danger",
		"note": "info", "important": "info", "tip": "success", "caution": "danger",
	}
)

// quote is a quote, or a callout by its first line.
func (r *reader) quote(n ast.Node) tree {
	content := r.blocks(n)
	if len(content) == 0 || content[0]["type"] != "paragraph" {
		return block("blockquote", nil, filled(content))
	}
	words, _ := content[0]["content"].([]tree)
	first, _ := words[0]["text"].(string)
	m := calloutLine.FindStringSubmatch(strings.TrimSpace(first))
	if m == nil || calloutKinds[strings.ToLower(m[1])] == "" || len(words) > 1 && words[1]["type"] != "hardBreak" {
		return block("blockquote", nil, content)
	}
	if len(words) > 2 {
		content[0] = block("paragraph", nil, words[2:])
	} else {
		content = content[1:]
	}
	return block("callout", tree{"kind": calloutKinds[strings.ToLower(m[1])]}, filled(content))
}

func (r *reader) list(n *ast.List) tree {
	kind, itemKind, attributes := "bulletList", "listItem", tree(nil)
	switch {
	case n.IsOrdered():
		kind, attributes = "orderedList", tree{"start": n.Start}
	case r.ofTasks(n):
		kind, itemKind = "taskList", "taskItem"
	}
	var items []tree
	for item := n.FirstChild(); item != nil; item = item.NextSibling() {
		var is tree
		if itemKind == "taskItem" {
			is = tree{"checked": boxOf(item).IsChecked}
		}
		content := r.blocks(item)
		if len(content) == 0 || content[0]["type"] != "paragraph" {
			content = append(filled(nil), content...)
		}
		items = append(items, block(itemKind, is, content))
	}
	return block(kind, attributes, items)
}

// ofTasks reports whether every item of a list has a box to tick; each box
// asks for its list.
func (r *reader) ofTasks(n *ast.List) bool {
	all, known := r.tasks[n]
	if known {
		return all
	}
	all = true
	for item := n.FirstChild(); item != nil && all; item = item.NextSibling() {
		all = boxOf(item) != nil
	}
	r.tasks[n] = all
	return all
}

func boxOf(item ast.Node) *extended.TaskCheckBox {
	if item.FirstChild() == nil {
		return nil
	}
	box, _ := item.FirstChild().FirstChild().(*extended.TaskCheckBox)
	return box
}

func (r *reader) table(n *extended.Table) tree {
	var rows []tree
	for row := n.FirstChild(); row != nil; row = row.NextSibling() {
		kind := "tableCell"
		if _, head := row.(*extended.TableHeader); head {
			kind = "tableHeader"
		}
		var cells []tree
		for c := row.FirstChild(); c != nil; c = c.NextSibling() {
			attributes := tree{}
			if cell, ok := c.(*extended.TableCell); ok && cell.Alignment != extended.AlignNone {
				attributes["align"] = cell.Alignment.String()
			}
			cells = append(cells, block(kind, attributes, filled(r.paragraph(r.inline(c)))))
		}
		rows = append(rows, block("tableRow", nil, cells))
	}
	return block("table", nil, rows)
}

// liveBlock is a paragraph that holds a live block's link alone, as
// liveLink writes it; nil for any other.
func (r *reader) liveBlock(n ast.Node) tree {
	link, ok := n.FirstChild().(*ast.Link)
	if !ok || link.NextSibling() != nil || r.parameters == nil {
		return nil
	}
	rest, ok := strings.CutPrefix(address(link.Destination), LiveBlockLink)
	if !ok {
		return nil
	}
	escaped, query, _ := strings.Cut(rest, "?")
	kind, err := url.PathUnescape(escaped)
	values, bad := url.ParseQuery(query)
	if err != nil || bad != nil {
		return nil
	}
	return block(liveBlock, tree{"kind": kind, "params": r.parameters(kind, values)}, nil)
}

func address(destination []byte) string {
	return string(util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations(destination))))
}
