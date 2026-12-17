// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package markdown reads a message's Markdown as the web app renders it
// (react-markdown with remark-gfm, web/src/features/chat/markdown):
// GitHub Flavored Markdown with footnotes. Mentions, link previews and the
// record's foreign-input check parse with it, so none of them sees less
// of a text than its reader does: a footnote's content renders as
// Markdown, and its mentions and links count.
package markdown

import (
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
)

var reader = goldmark.New(goldmark.WithExtensions(extension.GFM, extension.Footnote))

// Parse returns the document source holds.
func Parse(source []byte) ast.Node {
	return reader.Parser().Parse(text.NewReader(source))
}
