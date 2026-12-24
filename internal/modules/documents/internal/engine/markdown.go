// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package engine

import (
	"regexp"
	"strconv"
	"strings"

	prosemirror "github.com/zweiundeins/prosemirror-go"
)

type (
	writer = prosemirror.MarkdownWriter[Operations]
	node   = prosemirror.Node
)

// Operations tells the operation that answers a kind of live block, ""
// for a kind it does not know.
type Operations func(kind string) string

// Markdown is the document for the API, search, exports and agents. A
// mention stays the token a message has. A carriage return would end a line
// for whoever reads it and leave the block's quote or list with it.
// A live block is a link named after its operation (operations).
func (d Doc) Markdown(operations Operations) string {
	if d.None() {
		return ""
	}
	out := markdown.Render(d.node, operations)
	return strings.TrimRight(strings.ReplaceAll(out, "\r", " "), "\n")
}

// lineStart is text at the start of a line that Markdown would read as
// another block; what may stand anywhere the package escapes.
var lineStart = regexp.MustCompile(`(?m)^(\s*)([-+=]|\d+[.)])(\s|$|[-=])`)

func escapeLines(s string) string {
	return lineStart.ReplaceAllStringFunc(s, func(m string) string {
		at := strings.IndexAny(m, "-+=.)")
		return m[:at] + `\` + m[at:]
	})
}

var markdown = &prosemirror.Markdown[Operations]{
	Verbatim: []string{"code"},
	Nodes: map[string]func(w *writer, n *node){
		"paragraph": func(w *writer, n *node) {
			for line := range strings.SplitSeq(escapeLines(w.Inline(n)), "\n") {
				w.Line(line)
			}
		},
		"heading": func(w *writer, n *node) {
			level, _ := n.AttrInt("level")
			w.Line(strings.Repeat("#", max(1, level)) + " " + oneLine(w.Inline(n)))
		},
		"blockquote":     func(w *writer, n *node) { w.Blocks(n.Content().Nodes(), "> ", "> ") },
		"horizontalRule": func(w *writer, _ *node) { w.Line("---") },
		"hardBreak":      func(w *writer, _ *node) { w.Write("\n") },
		"mention":        func(w *writer, n *node) { w.Write("<@" + n.AttrString("id") + ">") },
		"callout": func(w *writer, n *node) {
			w.Line("> [!" + strings.ToUpper(n.AttrString("kind")) + "]")
			w.Blocks(n.Content().Nodes(), "> ", "> ")
		},
		"codeBlock":   codeBlock,
		"bulletList":  func(w *writer, n *node) { list(w, n, func(int, *node) string { return "- " }) },
		"orderedList": orderedList,
		"taskList": func(w *writer, n *node) {
			list(w, n, func(_ int, item *node) string {
				if item.AttrBool("checked") {
					return "- [x] "
				}
				return "- [ ] "
			})
		},
		"table":   table,
		liveBlock: liveLink,
	},
	Marks: map[string]func(w *writer, m *prosemirror.Mark, n *node, s string) string{
		"bold":   func(_ *writer, _ *prosemirror.Mark, _ *node, s string) string { return "**" + s + "**" },
		"italic": func(_ *writer, _ *prosemirror.Mark, _ *node, s string) string { return "*" + s + "*" },
		"strike": func(_ *writer, _ *prosemirror.Mark, _ *node, s string) string { return "~~" + s + "~~" },
		"code": func(_ *writer, _ *prosemirror.Mark, n *node, _ string) string {
			// An empty line would end the paragraph, and with it the code,
			// whose text is not escaped.
			text := oneLine(n.Text())
			ticks := fence(text, 1)
			if len(ticks) > 1 {
				return ticks + " " + text + " " + ticks
			}
			return ticks + text + ticks
		},
		"link": func(_ *writer, m *prosemirror.Mark, _ *node, s string) string {
			href, _ := m.Attr("href").(string)
			return "[" + s + "](<" + strings.NewReplacer("<", "%3C", ">", "%3E").Replace(href) + ">)"
		},
	},
}

func oneLine(s string) string { return strings.ReplaceAll(s, "\n", " ") }

// fence is a run of backticks longer than any in s, at least least long.
func fence(s string, least int) string {
	longest, run := 0, 0
	for _, r := range s {
		if r != '`' {
			run = 0
			continue
		}
		run++
		longest = max(longest, run)
	}
	if longest == 0 {
		return strings.Repeat("`", least)
	}
	return strings.Repeat("`", max(least, longest+1))
}

func codeBlock(w *writer, n *node) {
	text := n.TextBetween(0, n.Content().Size(), "\n", nil)
	ticks := fence(text, 3)
	w.Line(ticks + n.AttrString("language"))
	for line := range strings.SplitSeq(text, "\n") {
		w.Line(line)
	}
	w.Line(ticks)
}

func orderedList(w *writer, n *node) {
	start, _ := n.AttrInt("start")
	list(w, n, func(i int, _ *node) string { return strconv.Itoa(start+i) + ". " })
}

// list writes each item behind its marker, its further lines under the
// item's text; a task's box is no part of that indent.
func list(w *writer, n *node, marker func(i int, item *node) string) {
	for i, item := range n.Content().Nodes() {
		m := marker(i, item)
		indent := strings.IndexByte(m, ' ') + 1
		w.Blocks(item.Content().Nodes(), m, strings.Repeat(" ", indent))
	}
}

// table writes a pipe table, whose first row is the head: Markdown has
// neither a table without one nor blocks or spans in a cell.
func table(w *writer, n *node) {
	for i, row := range n.Content().Nodes() {
		cells := row.Content().Nodes()
		texts := make([]string, len(cells))
		for c, cell := range cells {
			var parts []string
			for _, b := range cell.Content().Nodes() {
				parts = append(parts, oneLine(plain(w, b)))
			}
			texts[c] = strings.Join(parts, " ")
		}
		w.Line("| " + strings.Join(texts, " | ") + " |")
		if i == 0 {
			w.Line("|" + strings.Repeat(" --- |", len(cells)))
		}
	}
}

// plain is a block's inline Markdown, or the one of the blocks in it.
func plain(w *writer, n *node) string {
	if n.IsTextblock() {
		return w.Inline(n)
	}
	var parts []string
	for _, c := range n.Content().Nodes() {
		parts = append(parts, plain(w, c))
	}
	return strings.Join(parts, " ")
}
