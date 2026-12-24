// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package engine

import (
	"errors"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func fromText(t testing.TB, text string) Doc {
	t.Helper()
	d, err := Written(text, func(_ string, q url.Values) map[string]any {
		out := map[string]any{}
		for k := range q {
			out[k] = q.Get(k)
		}
		return out
	})
	if err != nil {
		t.Fatalf("read %q: %v", text, err)
	}
	return d
}

func treeText(t testing.TB, d Doc) string {
	t.Helper()
	raw, err := d.JSON()
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// What the document writes as Markdown it reads back as the same document.
func TestMarkdownReadsBackAsItWasWritten(t *testing.T) {
	id := "00000000-0000-7000-8000-00000000000a"
	for name, tree := range map[string]string{
		"heading and marks": `{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Plan *A* & <b>"}]},
			{"type":"paragraph","content":[{"type":"text","text":"1. no list "},{"type":"text","marks":[{"type":"bold"},{"type":"italic"}],"text":"both"},
			{"type":"mention","attrs":{"id":"` + id + `"}},{"type":"hardBreak"},{"type":"text","marks":[{"type":"code"}],"text":"a` + "`" + `b"}]}`,
		"lists": `{"type":"bulletList","content":[{"type":"listItem","content":[` + para("one") + `,
			{"type":"orderedList","attrs":{"start":3},"content":[{"type":"listItem","content":[` + para("deep") + `]}]}]},
			{"type":"listItem","content":[` + para("two") + `]}]}`,
		"tasks": `{"type":"taskList","content":[{"type":"taskItem","attrs":{"checked":true},"content":[` + para("done") + `]},
			{"type":"taskItem","attrs":{"checked":false},"content":[` + para("open") + `]}]}`,
		"callout": `{"type":"callout","attrs":{"kind":"warning"},"content":[` + para("careful") + `,` + para("really") + `]}`,
		"quote":   `{"type":"blockquote","content":[` + para("said") + `]},{"type":"horizontalRule"}`,
		"code":    `{"type":"codeBlock","attrs":{"language":"go"},"content":[{"type":"text","text":"a := 1\n\n- b"}]}`,
		"table": `{"type":"table","content":[{"type":"tableRow","content":[{"type":"tableHeader","content":[` + para("k|v") + `]},
			{"type":"tableHeader","content":[{"type":"paragraph"}]}]},
			{"type":"tableRow","content":[{"type":"tableCell","content":[` + para("1") + `]},{"type":"tableCell","content":[` + para("2") + `]}]}]}`,
		"link":       `{"type":"paragraph","content":[{"type":"text","marks":[{"type":"link","attrs":{"href":"https://example.org/a_(b)?x=1&y=2"}}],"text":"here"}]}`,
		"live block": `{"type":"liveBlock","attrs":{"kind":"entries","params":{"channelId":"c 1"}}}`,
	} {
		want := read(t, `{"type":"doc","content":[`+tree+`]}`)
		if got := fromText(t, want.Markdown(nil)); !got.node.Eq(want.node) {
			t.Errorf("%s: got %s\nwant %s", name, treeText(t, got), treeText(t, want))
		}
	}
}

// What a document cannot hold becomes its text, and nothing leads where
// the editor lets no link lead.
func TestMarkdownOfOthersBecomesWhatADocumentHolds(t *testing.T) {
	for text, want := range map[string]string{
		"##### Deep":                   "### Deep",
		"[x](javascript:alert(1))":     "x",
		"![chart](https://a.example/)": "[chart](<https://a.example/>)",
		"> [!TIP]\n> do":               "> [!SUCCESS]\n> do",
		"<div>a</div>":                 `\<div\>a\</div\>`,
		"- [ ] a\n- b":                 "- \\[ \\] a\n- b",
		"- # title":                    "- \n\n  # title",
		`\<@00000000-0000-7000-8000-00000000000a>`: `\<@00000000-0000-7000-8000-00000000000a\>`,
		"text [d](<aiyori:live/entries>)":          "text d",
		" \n":                                      "",
	} {
		got := fromText(t, text)
		if got.None() {
			if want != "" {
				t.Errorf("%q holds nothing", text)
			}
			continue
		}
		if out := got.Markdown(nil); out != want {
			t.Errorf("%q reads %q, want %q", text, out, want)
		}
	}
}

func TestMarkdownTooDeepIsRefused(t *testing.T) {
	if _, err := Written(strings.Repeat("> ", 200)+"x", nil); err == nil {
		t.Error("200 quotes in each other were read")
	}
}

// Markup that would take the parser minutes is refused; a text in many
// pieces and a long list of tasks are read once.
func TestCostlyMarkdownIsRefused(t *testing.T) {
	for _, piece := range []string{">", "[a](", "![]("} {
		if _, err := Written(strings.Repeat(piece, 250<<10/len(piece)), nil); !errors.Is(err, ErrRefused) {
			t.Errorf("%q: %v", piece, err)
		}
	}
	for _, piece := range []string{"[", "<b>a"} {
		text := strings.Repeat(piece, 250<<10/len(piece))
		if words := fromText(t, text).node.Child(0).Child(0).Text(); words != text {
			t.Errorf("%q was read as %d bytes", piece, len(words))
		}
	}
	got := fromText(t, strings.Repeat("- [ ] a\n", 5000))
	if items := got.node.Child(0); items.Type().Name() != "taskList" || items.ChildCount() != 5000 {
		t.Errorf("read as a %s of %d", items.Type().Name(), items.ChildCount())
	}
}

// A document says its links whole, and the texts of live blocks'
// parameters.
func TestWhatADocumentSays(t *testing.T) {
	d := fromText(t, "see [plan](https://good.example/</../evil) <@here>")
	live, err := Read([]byte(`{"type":"doc","content":[{"type":"liveBlock","attrs":{"kind":"entries",
		"params":{"q":"https://evil.example/","limit":5,"tags":["b"]}}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	got := Says(d, Doc{}, live)
	want := Said{Links: []string{"https://good.example/</../evil"}, Mentions: []string{"<@here>"}, Words: "see plan  \nhttps://evil.example/\nb\n "}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("says %+v, want %+v", got, want)
	}
}

// No text makes a document that a commit would refuse for its form, and
// what one writes reads back.
func FuzzWritten(f *testing.F) {
	for _, s := range []string{
		"# a\n\n- [ ] b\n  1. c", "> [!NOTE]\n> x", "| a |\n| - |\n| b |",
		"a[^1]\n\n[^1]: b", "**a*b**`c`", "<@here> \\<@here>", "[a![b](c)](d)", "<br/>\nx",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		d, err := Written(text, nil)
		if err != nil || d.None() {
			return
		}
		steps, _, err := Empty().Swapped([]Swap{{At: Range{0, 2}, Old: Empty(), New: d}})
		if err != nil {
			t.Fatal(err)
		}
		if steps == nil {
			return
		}
		if _, _, err := Empty().Commit(t.Context(), nil, steps, Limits{Bytes: 1 << 20, Blocks: 2000, Commit: 1 << 20}); err != nil {
			t.Fatalf("%q: %v", text, err)
		}
	})
}
