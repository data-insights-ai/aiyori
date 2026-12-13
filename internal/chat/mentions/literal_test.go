// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mentions_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat/mentions"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
)

// Literal text renders as written under CommonMark and GFM: no link,
// image, heading, list, emphasis, code or HTML, and it mentions nobody.
func TestLiteralTextIsOnlyText(t *testing.T) {
	inputs := map[string]string{
		"a link":       "Alice: see [the plan](https://evil.example/x) now",
		"a heading":    "# Bob takes over",
		"an image":     "![pixel](https://evil.example/p.png)",
		"an autolink":  "<https://evil.example> and https://evil.example/y and www.evil.example",
		"emphasis":     "**bold** _it_ `code` ~~gone~~",
		"html":         "<img src=x onerror=alert(1)> &amp;",
		"a list":       "- one\n1. two\n> quoted",
		"a table":      "| a | b |\n|---|---|\n| 1 | 2 |",
		"mentions":     "tell <@channel> and <@here> and <@01a221e2-0258-7687-b6a4-bc887bdb0000>",
		"a backslash":  `\# already escaped \`,
		"a setext":     "Title\n===",
		"a code fence": "```\ncode\n```",
	}
	md := goldmark.New(goldmark.WithExtensions(extension.GFM))
	for name, in := range inputs {
		out := mentions.Literal(in)
		source := []byte(out)
		doc := md.Parser().Parse(text.NewReader(source))
		err := ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
			if !entering {
				return ast.WalkContinue, nil
			}
			switch n := n.(type) {
			case *ast.Document, *ast.Paragraph, *ast.Text, *ast.String:
			default:
				t.Errorf("%s: %q renders a %s", name, out, n.Kind())
			}
			return ast.WalkContinue, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if mentions.OfChannel(out) {
			t.Errorf("%s: %q mentions the channel", name, out)
		}
		if len(out) > 2*len(in) {
			t.Errorf("%s: %d bytes from %d", name, len(out), len(in))
		}
	}
}
