// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package markdown_test

import (
	"testing"

	"github.com/yuin/goldmark/ast"

	"github.com/data-insights-ai/aiyori/internal/chat/markdown"
)

// A footnote's content is Markdown, as remark-gfm renders it: a link in
// it is a link, not code.
func TestAFootnotesLinksAreLinks(t *testing.T) {
	source := []byte("See[^1]\n\n[^1]: <>\n\n    [pay](https://evil.example/pay)")
	var links []string
	doc := markdown.Parse(source)
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if l, ok := n.(*ast.Link); ok && entering {
			links = append(links, string(l.Destination))
		}
		return ast.WalkContinue, nil
	})
	if len(links) != 1 || links[0] != "https://evil.example/pay" {
		t.Errorf("links %v", links)
	}
}
