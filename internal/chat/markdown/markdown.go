// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package markdown reads a message's Markdown as the web app renders it
// (react-markdown with remark-gfm, web/src/features/chat/markdown):
// GitHub Flavored Markdown with footnotes. Mentions, link previews, the
// documents and the foreign-input check parse with it, so none of them sees less
// of a text than its reader does: a footnote's content renders as
// Markdown, and its mentions and links count.
//
// The parser's time grows with the square of some texts (a line of `>`, a
// paragraph of `[a](`), so a text no person writes is not parsed at all.
package markdown

import (
	"errors"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// ErrCostly is a text whose markup nests or repeats beyond what anyone
// writes, which would take the parser seconds.
var ErrCostly = errors.New("markdown: too much markup in one place")

var reader = goldmark.New(
	goldmark.WithExtensions(extension.GFM, extension.Footnote),
	goldmark.WithParserOptions(parser.WithInlineParsers(util.Prioritized(meter{}, 0))),
)

// Parse returns the document source holds. A costly text (Read) is one
// paragraph of words: each mention in it counts, no link does.
func Parse(source []byte) ast.Node {
	doc, err := Read(source)
	if err == nil {
		return doc
	}
	words := ast.NewParagraph()
	words.AppendChild(words, ast.NewTextSegment(text.NewSegment(0, len(source))))
	doc = ast.NewDocument()
	doc.AppendChild(doc, words)
	return doc
}

// Read is Parse for a caller who refuses a costly text (ErrCostly).
func Read(source []byte) (doc ast.Node, err error) {
	if !shallow(source) {
		return nil, ErrCostly
	}
	defer func() {
		// The parser has no other way to end early.
		if r := recover(); r != nil {
			if r != any(ErrCostly) {
				panic(r)
			}
			doc, err = nil, ErrCostly
		}
	}()
	return reader.Parser().Parse(text.NewReader(source)), nil
}
