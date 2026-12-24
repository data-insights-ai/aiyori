// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package markdown_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/yuin/goldmark/ast"

	"github.com/data-insights-ai/aiyori/internal/chat/markdown"
)

// What would take the parser seconds or minutes is not parsed: read as
// words, or refused by who asks.
func TestACostlyTextIsNotParsed(t *testing.T) {
	const size = 250_000
	for _, piece := range []string{">", "> ", "- ", "[a](", "![](", "[a][", "[", "![", "*a_ ", "[*a](b)", "[a](<", "[a]: b\n", "1. "} {
		text := []byte(strings.Repeat(piece, size/len(piece)))
		if _, err := markdown.Read(text); !errors.Is(err, markdown.ErrCostly) {
			t.Errorf("%q was read: %v", piece, err)
		}
		words, ok := markdown.Parse(text).FirstChild().(*ast.Paragraph)
		if !ok || words.ChildCount() != 1 {
			t.Errorf("%q is not words", piece)
		}
	}
	table := strings.Repeat("|a", 2000) + "\n" + strings.Repeat("|-", 2000) + "\n" + strings.Repeat("|\n", 2000)
	if _, err := markdown.Read([]byte(table)); !errors.Is(err, markdown.ErrCostly) {
		t.Errorf("a table of 4 million cells was read: %v", err)
	}
}

// Long texts as people and programs write them are read.
func TestALongTextIsRead(t *testing.T) {
	for name, text := range map[string]string{
		"paragraphs": strings.Repeat("A **bold** word, `code` and [a link](https://example.com/a?b=c), for <@channel>.\n\n", 3000),
		"list":       strings.Repeat("- [x] done with *it*\n  - and [more](https://example.com)\n", 4000),
		"table":      "|a|b|c|d|e|\n|-|-|-|-|-|\n" + strings.Repeat("| 1 | **2** | `3` | [4](https://example.com) | 5 |\n", 5000),
		"quote":      strings.Repeat("> said *so*\n>\n", 5000),
		"code":       "```\n" + strings.Repeat("if a[i] < b[(j)] { c = *d }\n", 8000) + "```",
		"one line":   strings.Repeat("words of *one* paragraph ", 1000),
	} {
		if _, err := markdown.Read([]byte(text)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
