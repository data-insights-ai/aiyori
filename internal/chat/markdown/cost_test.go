// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package markdown_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/yuin/goldmark/ast"

	"github.com/data-insights-ai/aiyori/internal/chat/markdown"
)

// message is the longest message there is, in characters.
const message = 40_000

// What would take the parser seconds or minutes is not parsed: read as
// words, or refused by who asks.
func TestACostlyTextIsNotParsed(t *testing.T) {
	const size = 250_000
	for _, piece := range []string{">", "> ", "+ ", "[^1]: ", "[a](", "![](", "*a_ ", "[*a](b)", "[a](<", "[a]: b\n", "[a] b\n", "1. "} {
		text := []byte(strings.Repeat(piece, size/len(piece)))
		if _, err := markdown.Read(text); !errors.Is(err, markdown.ErrCostly) {
			t.Errorf("%q was read: %v", piece, err)
		}
		words, ok := markdown.Parse(text).FirstChild().(*ast.Paragraph)
		if !ok || words.ChildCount() != 1 {
			t.Errorf("%q is not words", piece)
		}
	}
	for _, piece := range []string{">", "[a](", "*a_ "} {
		if _, err := markdown.Read([]byte(strings.Repeat(piece, message/len(piece)))); !errors.Is(err, markdown.ErrCostly) {
			t.Errorf("%q in a message was read: %v", piece, err)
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

// A message is read whatever people paste into it, without a blank line
// anywhere.
func TestAPastedTextIsRead(t *testing.T) {
	for name, line := range map[string]string{
		"rows":        "user_id,first_name,is_active,2026-01-02\n",
		"JSON lines":  `{"foo_bar": [1, 2], "a_b": {"c_d": "x_y"}}` + "\n",
		"SQL":         "SELECT t.foo_bar, `x_y` FROM a_b WHERE c_d < 5 AND e[1] > 3 -- *all*\n",
		"transcript":  "bob: *yes*, see [the plan](https://a.example/b_c) and `run_it`\n",
		"log":         "10:02:11 [worker_1] <job_id=17> a_b.go:12 (retry) *** [x][y] took_ms=5\n",
		"code":        "m[i][j] = a_b[i](x, y) * f(_z) // see [1]\n",
		"sums":        "a = b * c * d * e * f\n",
		"links alone": "[a](https://a.example)",
	} {
		text := strings.Repeat(line, message/len(line))
		if _, err := markdown.Read([]byte(text)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// openers is what opens a block or a mark, or ends a line in a way of its
// own: repeated, they are what the parser is slowest with.
var openers = []string{
	">", "> ", "- ", "+ ", "1. ", "[^1]: ", "[^1]", "[a]: b", "[a]", "# ", "=", "```", "<div>", "<!--", "<a ", "<", "&amp;", "[", "![", "](", ")", "(",
	"*", "_", "~~", "`", "\\", "|", "|-", "www.a.b", "http://", "a@b.c", "[ ] ", "a", " ", "\t", "\n", "\n\n", "\u00a0\n", "\u0085\n", "\u3000\n",
}

// The net under the bound: whatever is repeated, the text is read or
// refused. One the bound misses hangs here for minutes.
func TestNothingRepeatedHangsTheParser(t *testing.T) {
	const size = 64 << 10
	for _, a := range openers {
		for _, b := range []string{"", "\n", " b\n"} {
			text := []byte(strings.Repeat(a+b, size/len(a+b)))
			if _, err := markdown.Read(text); err != nil && !errors.Is(err, markdown.ErrCostly) {
				t.Errorf("%q: %v", a+b, err)
			}
		}
	}
}

// Repeated up to the size of a document's edit, a text is read or refused;
// one that takes too long the fuzzer reports as hanging.
func FuzzRead(f *testing.F) {
	f.Add("[^1]: a\n\n", "[^1]\n")
	f.Add("- a\n\n  ", "> [a](<b>) *c*\n")
	f.Add("| a |\n|-|\n", "| `b` ")
	f.Fuzz(func(t *testing.T, head, piece string) {
		if piece == "" {
			return
		}
		text := head + strings.Repeat(piece, max(1, (512<<10)/len(piece)))
		doc, err := markdown.Read([]byte(text))
		if (doc == nil) != errors.Is(err, markdown.ErrCostly) {
			t.Fatalf("read as %v, %v", doc, err)
		}
	})
}
