// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package engine

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/ast"
	extended "github.com/yuin/goldmark/extension/ast"
	prosemirror "github.com/zweiundeins/prosemirror-go"
)

// inline are the words of a block with their marks.
func (r *reader) inline(n ast.Node) []tree {
	w := &words{}
	r.words(w, n, nil)
	w.flush()
	w.settle()
	for len(w.out) > 0 && w.out[len(w.out)-1]["type"] == "hardBreak" {
		w.out = w.out[:len(w.out)-1]
	}
	return w.out
}

func (r *reader) words(w *words, parent ast.Node, marks []tree) {
	for n := parent.FirstChild(); n != nil; n = n.NextSibling() {
		switch n := n.(type) {
		case *ast.Text:
			w.raw(string(n.Value(r.src)), marks)
			if n.SoftLineBreak() || n.HardLineBreak() {
				w.node(block("hardBreak", nil, nil))
			}
		case *ast.String:
			w.raw(string(n.Value), marks)
		case *ast.CodeSpan:
			w.text(oneLine(string(textOf(n, r.src))), []tree{{"type": "code"}})
		case *ast.RawHTML:
			w.text(oneLine(string(n.Segments.Value(r.src))), marks)
		case *ast.AutoLink:
			to := string(n.URL(r.src))
			if n.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(strings.ToLower(to), "mailto:") {
				to = "mailto:" + to
			}
			w.text(string(n.Label(r.src)), linked(marks, to))
		case *extended.FootnoteLink:
			w.text("["+strconv.Itoa(n.Index)+"]", marks)
		case *extended.TaskCheckBox:
			r.box(w, n, marks)
		case *extended.FootnoteBacklink:
		default:
			r.words(w, n, inside(n, marks))
		}
	}
}

// inside are the marks of the words within n, which stands within marks.
func inside(n ast.Node, marks []tree) []tree {
	switch n := n.(type) {
	case *ast.Emphasis:
		if n.Level == 2 {
			return with(marks, tree{"type": "bold"})
		}
		return with(marks, tree{"type": "italic"})
	case *extended.Strikethrough:
		return with(marks, tree{"type": "strike"})
	case *ast.Link:
		return linked(marks, address(n.Destination))
	case *ast.Image:
		return linked(marks, address(n.Destination))
	}
	return marks
}

// box writes a task's box where the list is none of tasks.
func (r *reader) box(w *words, n *extended.TaskCheckBox, marks []tree) {
	list, ok := n.Parent().Parent().Parent().(*ast.List)
	if ok && !list.IsOrdered() && r.ofTasks(list) {
		return
	}
	box := "[ ] "
	if n.IsChecked {
		box = "[x] "
	}
	w.text(box, marks)
}

func textOf(n ast.Node, src []byte) []byte {
	var out []byte
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		if t, ok := c.(*ast.Text); ok {
			out = append(out, t.Segment.Value(src)...)
		}
	}
	return out
}

// linked adds a link to an address the editor may hold; one within a link
// keeps the outer, and words whose link leads elsewhere stay words.
func linked(marks []tree, to string) []tree {
	if _, ok := prosemirror.SafeHref(to); !ok || len(to) > maxAttr || slices.ContainsFunc(marks, func(m tree) bool { return m["type"] == "link" }) {
		return marks
	}
	return with(marks, tree{"type": "link", "attrs": tree{"href": to}})
}

// with is marks with m, in the schema's order, each kind once.
func with(marks []tree, m tree) []tree {
	if slices.ContainsFunc(marks, func(o tree) bool { return o["type"] == m["type"] }) {
		return marks
	}
	out := append(slices.Clone(marks), m)
	slices.SortFunc(out, func(a, b tree) int { return rank(a) - rank(b) })
	return out
}

func rank(m tree) int {
	return slices.IndexFunc(schema.Marks(), func(t *prosemirror.MarkType) bool { return t.Name() == m["type"] })
}

// words collects a block's inline nodes; Markdown's text comes in pieces,
// which may cut a mention's token or an entity.
type words struct {
	out     []tree
	pending []byte
	marks   []tree
	// said is the text of the last of out while more of it may come.
	said []byte
}

func (w *words) raw(s string, marks []tree) {
	if !sameMarks(w.marks, marks) {
		w.flush()
	}
	w.pending, w.marks = append(w.pending, s...), marks
}

func (w *words) node(n tree) {
	w.flush()
	w.push(n)
}

// push adds a node behind the last text, which is whole then.
func (w *words) push(n tree) {
	w.settle()
	w.out = append(w.out, n)
}

func (w *words) settle() {
	if len(w.said) > 0 {
		w.out[len(w.out)-1]["text"] = string(w.said)
		w.said = nil
	}
}

func (w *words) text(s string, marks []tree) {
	w.flush()
	w.add(s, marks)
}

func (w *words) add(s string, marks []tree) {
	if s == "" {
		return
	}
	if len(w.said) > 0 {
		had, _ := w.out[len(w.out)-1]["marks"].([]tree)
		if sameMarks(had, marks) {
			w.said = append(w.said, s...)
			return
		}
	}
	n := tree{"type": "text"}
	if len(marks) > 0 {
		n["marks"] = marks
	}
	w.push(n)
	w.said = append(w.said, s...)
}

// mentionToken is a mention as a message's text has it; one behind a
// backslash is text.
var mentionToken = regexp.MustCompile(`\\.|<@((?:group:)?[0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}|channel|here)>`)

func (w *words) flush() {
	raw, marks := string(w.pending), w.marks
	w.pending, w.marks = nil, nil
	at := 0
	for _, m := range mentionToken.FindAllStringSubmatchIndex(raw, -1) {
		if m[2] < 0 {
			continue
		}
		w.add(plainOf(raw[at:m[0]]), marks)
		w.push(block("mention", tree{"id": strings.ToLower(raw[m[2]:m[3]])}, nil))
		at = m[1]
	}
	w.add(plainOf(raw[at:]), marks)
}

func plainOf(raw string) string { return address([]byte(raw)) }

func sameMarks(a, b []tree) bool {
	return slices.EqualFunc(a, b, func(x, y tree) bool {
		hx, _ := x["attrs"].(tree)
		hy, _ := y["attrs"].(tree)
		return x["type"] == y["type"] && hx["href"] == hy["href"]
	})
}
