// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package engine

import (
	"bufio"
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	prosemirror "github.com/zweiundeins/prosemirror-go"
)

var roomy = Limits{Bytes: 2 << 20, Blocks: 2000, Time: time.Minute}

func read(t testing.TB, raw string) Doc {
	t.Helper()
	d, err := Read([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func para(text string) string {
	return fmt.Sprintf(`{"type":"paragraph","content":[{"type":"text","text":%q}]}`, text)
}

func insert(at int, node string) string {
	return fmt.Sprintf(`{"stepType":"replace","from":%d,"to":%[1]d,"slice":{"content":[%s]}}`, at, node)
}

type history struct {
	Seed    int
	Commits []struct {
		Version int
		Steps   jsontext.Value
		Kept    int
	}
	Doc jsontext.Value
}

func histories(t testing.TB) []history {
	t.Helper()
	raw, err := os.ReadFile("testdata/histories.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var out []history
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(nil, 1<<24)
	for sc.Scan() {
		var h history
		if err := json.Unmarshal(sc.Bytes(), &h, json.MatchCaseInsensitiveNames(true)); err != nil {
			t.Fatal(err)
		}
		out = append(out, h)
	}
	if len(out) == 0 {
		t.Fatal("no histories")
	}
	return out
}

// The browser wrote these histories with the same rule (together.test.ts):
// both must keep the same steps and end with the same document.
func TestCommitMovesStepsAsTheBrowserDoes(t *testing.T) {
	anyBlock := roomy
	anyBlock.LiveBlock = func(string, map[string]any) error { return nil }
	for _, h := range histories(t) {
		doc := Empty()
		var log []jsontext.Value
		for i, c := range h.Commits {
			next, applied, err := doc.Commit(t.Context(), log[c.Version:], anyMention(c.Steps), anyBlock)
			if err != nil {
				t.Fatalf("seed %d, commit %d: %v", h.Seed, i, err)
			}
			var kept []jsontext.Value
			if err := json.Unmarshal(applied, &kept); err != nil || len(kept) != c.Kept {
				t.Fatalf("seed %d, commit %d: kept %d steps (%v), the browser %d", h.Seed, i, len(kept), err, c.Kept)
			}
			doc, log = next, append(log, applied)
		}
		got, err := doc.JSON()
		if err != nil {
			t.Fatal(err)
		}
		if !same(t, got, anyMention(h.Doc)) {
			t.Errorf("seed %d:\n%.400s\nthe browser's:\n%.400s", h.Seed, got, h.Doc)
		}
	}
}

// anyMention gives the histories' short mention ids the form of real ones.
func anyMention(raw jsontext.Value) jsontext.Value {
	for i := range 5 {
		raw = bytes.ReplaceAll(raw, fmt.Appendf(nil, `"id":"u%d"`, i), fmt.Appendf(nil, `"id":"00000000-0000-7000-8000-00000000000%d"`, i))
	}
	return raw
}

func same(t *testing.T, a, b []byte) bool {
	t.Helper()
	var x, y any
	if err := errors.Join(json.Unmarshal(a, &x), json.Unmarshal(b, &y)); err != nil {
		t.Fatal(err)
	}
	return reflect.DeepEqual(x, y)
}

func TestCommitRefusesWhatBreaksARule(t *testing.T) {
	doc := read(t, `{"type":"doc","content":[`+para("Hallo 😀")+`]}`)
	mark := func(attrs string) string {
		return `{"stepType":"addMark","from":1,"to":3,"mark":{"type":"link","attrs":{` + attrs + `}}}`
	}
	deep := strings.Repeat(`{"type":"blockquote","content":[`, 40) + para("x") + strings.Repeat(`]}`, 40)
	for name, steps := range map[string]string{
		"no steps":             ``,
		"not JSON":             `{`,
		"unknown step":         `{"stepType":"docAttr","attr":"a","value":1}`,
		"unknown node":         insert(0, `{"type":"script"}`),
		"half an emoji":        insert(8, `{"type":"text","text":"x"}`),
		"script link":          mark(`"href":"javascript:alert(1)"`),
		"dressed-up link":      mark(`"href":"https://example.org","class":"button"`),
		"heading of level 9":   insert(0, `{"type":"heading","attrs":{"level":9}}`),
		"a NUL in a text":      insert(1, `{"type":"text","text":"a\\\u0000"}`),
		"mention of no id":     insert(1, `{"type":"mention","attrs":{"id":"Ann"}}`),
		"language with spaces": insert(0, `{"type":"codeBlock","attrs":{"language":"a b"}}`),
		"unknown callout":      insert(0, `{"type":"callout","attrs":{"kind":"x"},"content":[`+para("x")+`]}`),
		"list start is text":   insert(0, `{"type":"orderedList","attrs":{"start":"1"},"content":[{"type":"listItem","content":[`+para("x")+`]}]}`),
		"huge cell": insert(0, `{"type":"table","content":[
			{"type":"tableRow","content":[{"type":"tableCell","attrs":{"colspan":1e9},"content":[`+para("x")+`]}]}]}`),
		"too deep":       insert(0, deep),
		"past any stack": insert(0, strings.Repeat(`{"type":"blockquote","content":[`, 100000)),
		"too large":      insert(1, `{"type":"text","text":"`+strings.Repeat("x", DefaultCommitBytes)+`"}`),
		"too many names": `{"stepType":"addMark",` + strings.Repeat(`"a":1,`, maxKeys) + `"from":1,"to":3}`,
		"too many steps": strings.TrimSuffix(strings.Repeat(insert(1, `{"type":"text","text":"x"}`)+",", MaxSteps+1), ","),
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := doc.Commit(t.Context(), nil, jsontext.Value(`[`+steps+`]`), roomy)
			if !errors.Is(err, ErrRefused) {
				t.Fatalf("got %v, want refused", err)
			}
		})
	}
}

// What only looks like a NUL is a text about one.
func TestCommitTakesATextAboutANUL(t *testing.T) {
	doc := read(t, `{"type":"doc","content":[{"type":"paragraph"}]}`)
	next, _, err := doc.Commit(t.Context(), nil, jsontext.Value(`[`+insert(1, `{"type":"text","text":"a\\u0000"}`)+`]`), roomy)
	if err != nil || !slices.Equal(next.Texts(), []string{`a\u0000`}) {
		t.Errorf("got %q, %v", next.Texts(), err)
	}
}

func TestCommitKeepsADocumentInItsLimits(t *testing.T) {
	doc := read(t, `{"type":"doc","content":[`+para("one")+`,`+para("two")+`]}`)
	add := jsontext.Value(`[` + insert(0, para("three")) + `]`)
	if _, _, err := doc.Commit(t.Context(), nil, add, Limits{Bytes: 1 << 20, Blocks: 2}); !errors.Is(err, ErrRefused) {
		t.Errorf("a third block of two: %v", err)
	}
	if _, _, err := doc.Commit(t.Context(), nil, add, Limits{Bytes: 100, Blocks: 9}); !errors.Is(err, ErrRefused) {
		t.Errorf("past its size: %v", err)
	}
	// An admin lowered the limit: people can still shorten it.
	shorter, _, err := doc.Commit(t.Context(), nil, jsontext.Value(`[{"stepType":"replace","from":0,"to":5}]`), Limits{Bytes: 50, Blocks: 1})
	if err != nil || shorter.Markdown(nil) != "two" {
		t.Errorf("shortening: %q, %v", shorter.Markdown(nil), err)
	}
}

// Marks over a whole large document, set and taken back, are the costliest
// commit the trial found.
func TestCommitStopsAHostileOne(t *testing.T) {
	doc := read(t, `{"type":"doc","content":[`+strings.TrimSuffix(strings.Repeat(para("Zeile")+",", 2000), ",")+`]}`)
	whole := fmt.Sprintf(`"from":0,"to":%d,"mark":{"type":"bold"}}`, doc.node.Content().Size())
	pair := `{"stepType":"addMark",` + whole + `,{"stepType":"removeMark",` + whole
	steps := jsontext.Value(`[` + strings.TrimSuffix(strings.Repeat(pair+",", MaxSteps/2), ",") + `]`)
	if _, _, err := doc.Commit(t.Context(), nil, steps, Limits{Bytes: 2 << 20, Blocks: 4000, Time: time.Nanosecond}); !errors.Is(err, ErrRefused) {
		t.Fatalf("got %v, want refused by the clock", err)
	}
}

// One step that holds many, and one made on an older version.
func TestCommitHoldsEveryStepToTheClock(t *testing.T) {
	doc := read(t, `{"type":"doc","content":[`+para("Hallo")+`]}`)
	bold := `{"stepType":"addMark","from":1,"to":3,"mark":{"type":"bold"}}`
	gone := `{"stepType":"addMark","from":1,"to":3,"mark":{"type":"italic"}}`
	set := jsontext.Value(`[{"stepType":"markSet","steps":[` + bold + `,` + gone + `]}]`)
	next, applied, err := doc.Commit(t.Context(), nil, set, roomy)
	if err != nil || next.Markdown(nil) != "***Ha***llo" || !same(t, applied, set) {
		t.Fatalf("a set of marks: %q, %s, %v", next.Markdown(nil), applied, err)
	}
	tight := Limits{Bytes: 2 << 20, Blocks: 2000, Time: time.Nanosecond}
	if _, _, err := doc.Commit(t.Context(), nil, set, tight); !errors.Is(err, ErrRefused) {
		t.Errorf("a slow set on the newest version: %v, want refused", err)
	}
	if _, _, err := doc.Commit(t.Context(), []jsontext.Value{jsontext.Value(`[]`)}, set, tight); !errors.Is(err, ErrBehind) {
		t.Errorf("a slow set on an older version: %v, want behind", err)
	}
	c := clock{ctx: t.Context(), deadline: time.Now().Add(-time.Second), late: ErrBehind}
	steps, err := schema.ParseSteps(set)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := moveStep(c, doc.node, steps[0], prosemirror.NewMapping(nil)); !errors.Is(err, ErrBehind) {
		t.Errorf("within a set: %v", err)
	}
}

func TestMarkdownKeepsTextInItsBlock(t *testing.T) {
	for name, c := range map[string]struct{ doc, want string }{
		"code with an empty line": {`{"type":"paragraph","content":[{"type":"text","marks":[{"type":"code"}],"text":"a\n\n# b"}]}`, "`a  # b`"},
		"code in a quote": {`{"type":"callout","attrs":{"kind":"info"},"content":[
			{"type":"codeBlock","content":[{"type":"text","text":"a\r# b"}]}]}`, "> [!INFO]\n> ```\n> a # b\n> ```"},
	} {
		if got := read(t, `{"type":"doc","content":[`+c.doc+`]}`).Markdown(nil); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestMarkdown(t *testing.T) {
	const id = "00000000-0000-7000-8000-000000000001"
	doc := read(t, `{"type":"doc","content":[
{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Plan *A*"}]},
{"type":"paragraph","content":[{"type":"text","text":"1. no list "},{"type":"text","marks":[{"type":"bold"}],"text":"bold "},
	{"type":"mention","attrs":{"id":"`+id+`"}},{"type":"hardBreak"},{"type":"text","marks":[{"type":"code"}],"text":"a`+"`"+`b"}]},
{"type":"bulletList","content":[{"type":"listItem","content":[`+para("one")+`,
	{"type":"orderedList","attrs":{"start":3},"content":[{"type":"listItem","content":[`+para("deep")+`]}]}]},
	{"type":"listItem","content":[`+para("two")+`]}]},
{"type":"taskList","content":[{"type":"taskItem","attrs":{"checked":true},"content":[`+para("done")+`]}]},
{"type":"callout","attrs":{"kind":"warning"},"content":[`+para("careful")+`]},
{"type":"codeBlock","attrs":{"language":"go"},"content":[{"type":"text","text":"a := 1\n- b"}]},
{"type":"table","content":[
	{"type":"tableRow","content":[{"type":"tableHeader","content":[`+para("k|v")+`]},{"type":"tableHeader","content":[{"type":"paragraph"}]}]},
	{"type":"tableRow","content":[{"type":"tableCell","content":[`+para("1")+`,`+para("2")+`]},{"type":"tableCell","content":[`+para("3")+`]}]}]},
{"type":"paragraph","content":[{"type":"text","marks":[{"type":"link","attrs":{"href":"https://example.org/a_(b)"}}],"text":"here"}]}]}`)
	want := strings.Join([]string{
		`## Plan \*A\*`, "", `1\. no list **bold** <@` + id + `>`, "`` a`b ``", "", "- one", "", "  3. deep", "- two", "", "- [x] done", "",
		"> [!WARNING]", "> careful", "", "```go", "a := 1", "- b", "```", "", `| k\|v |  |`, "| --- | --- |", "| 1 2 | 3 |", "",
		"[here](<https://example.org/a_(b)>)",
	}, "\n")
	if got := doc.Markdown(nil); got != want {
		t.Errorf("got:\n%s\n\nwant:\n%s", got, want)
	}
}

// Damaged and made-up commits never panic, and what one leaves is a
// document that reads back.
func FuzzCommit(f *testing.F) {
	for _, h := range histories(f)[:5] {
		for _, c := range h.Commits {
			f.Add([]byte(anyMention(c.Steps)))
		}
	}
	base := read(f, `{"type":"doc","content":[`+para("Hallo 😀 Welt")+`,{"type":"bulletList","content":[{"type":"listItem","content":[`+para("eins")+`]}]}]}`)
	f.Fuzz(func(t *testing.T, steps []byte) {
		next, applied, err := base.Commit(t.Context(), nil, steps, Limits{Bytes: 1 << 16, Blocks: 200})
		if err != nil {
			return
		}
		raw, err := next.JSON()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Read(raw); err != nil {
			t.Fatalf("the document does not read back: %v", err)
		}
		again, _, err := base.Commit(t.Context(), nil, applied, Limits{Bytes: 1 << 16, Blocks: 200})
		if string(applied) != "[]" && (err != nil || !again.node.Eq(next.node)) {
			t.Fatalf("the steps as applied make another document: %v", err)
		}
	})
}

// The search counts a document's blocks of text as the web app does: by
// their place, wherever they stand, empty ones too.
func TestTheTextsAreTheBlocksInTheirOrder(t *testing.T) {
	d := read(t, `{"type":"doc","content":[{"type":"heading","attrs":{"level":1},"content":[{"type":"text","text":"Goals"}]},{"type":"paragraph"},`+
		`{"type":"bulletList","content":[{"type":"listItem","content":[`+para("one")+`,`+para("two")+`]}]}]}`)
	if got, want := d.Texts(), []string{"Goals", "", "one", "two"}; !reflect.DeepEqual(got, want) {
		t.Errorf("texts %q, want %q", got, want)
	}
}
