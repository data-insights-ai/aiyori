// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package search

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSnippetCutsAroundTheFirstMatch(t *testing.T) {
	text := strings.Repeat("filler ", 30) + "the Acción\nstarts here " + strings.Repeat("tail ", 60)
	parts := snippet(text, []string{"accion"})
	if len(parts) != 3 || parts[1] != (SnippetPart{Text: "Acción", Match: true}) {
		t.Fatalf("parts: %+v", parts)
	}
	if !strings.HasPrefix(parts[0].Text, "…filler") || !strings.HasSuffix(parts[0].Text, "the ") ||
		!strings.HasPrefix(parts[2].Text, " starts here tail") || !strings.HasSuffix(parts[2].Text, "tail…") {
		t.Errorf("context: %q / %q", parts[0].Text, parts[2].Text)
	}
	var length int
	for _, p := range parts {
		length += len([]rune(p.Text))
	}
	if length > snippetLength+2 {
		t.Errorf("length %d", length)
	}
}

func TestSnippetWithoutWordsIsTheBeginning(t *testing.T) {
	if got := snippet("  short\n\ntext ", nil); !slices.Equal(got, []SnippetPart{{Text: "short text"}}) {
		t.Errorf("got %+v", got)
	}
	if got := snippet("", []string{"x"}); len(got) != 0 {
		t.Errorf("empty: %+v", got)
	}
}

func TestMatchCountNeedsEveryWord(t *testing.T) {
	for _, c := range []struct {
		text  string
		words []string
		want  int
	}{
		{"Straße und Strasse", []string{"strasse"}, 2},
		{"e-mail me", []string{"e-mail"}, 1},
		{"ÆRØ island", []string{"aero", "isl"}, 2},
		{"release", []string{"release", "plan"}, 0},
	} {
		if got := MatchCount(c.text, c.words); got != c.want {
			t.Errorf("MatchCount(%q, %q) = %d, want %d", c.text, c.words, got, c.want)
		}
	}
}

func TestSnippetIsPlainText(t *testing.T) {
	text := "# Plan\n\n1. run `make test`\n- **bold** and ~~gone~~\n> read the [guide](https://example.org/ops)\n\n```go\nx := 1\n```"
	want := []SnippetPart{{Text: "Plan run make test bold and gone read the guide x := 1"}}
	if got := snippet(text, nil); !slices.Equal(got, want) {
		t.Errorf("got %+v", got)
	}
}

// Single emphasis loses its marks; an underscore or star inside a word or
// between spaces is text.
func TestSnippetDropsSingleEmphasis(t *testing.T) {
	for text, want := range map[string]string{
		"_Note:_ deploy *today*, (_soon_)": "Note: deploy today, (soon)",
		"***both*** and *two words*":       "both and two words",
		"call snake_case_name with 2 * 3":  "call snake_case_name with 2 * 3",
		"a lone _ or * stays":              "a lone _ or * stays",
	} {
		if got := snippet(text, nil); !slices.Equal(got, []SnippetPart{{Text: want}}) {
			t.Errorf("%q: got %+v", text, got)
		}
	}
}

// A snippet's cost grows with its text, not with its square (it was
// quadratic: the window counted the text from its start for each word).
// The work is counted, not timed, so a busy machine changes nothing: the
// characters the window reads stay within the snippet, however long the
// text, and ten times the text allocates at most about ten times as much.
func TestSnippetOfALongTextIsLinear(t *testing.T) {
	read := 0
	countRunes = func(s string) int { read += len(s); return utf8.RuneCountInString(s) }
	t.Cleanup(func() { countRunes = utf8.RuneCountInString })
	work := func(n int) (int, float64) {
		text := strings.Repeat("ä ", n)
		read = 0
		allocs := testing.AllocsPerRun(2, func() {
			for _, words := range [][]string{{"ä"}, {"x"}} {
				if len(snippet(text, words)) == 0 {
					t.Fatalf("no snippet for %q", words)
				}
			}
		})
		return read, allocs
	}
	shortRead, shortAllocs := work(2000)
	longRead, longAllocs := work(20000)
	if longRead > shortRead+4*snippetLength {
		t.Errorf("the window read %d bytes of 40000 characters, %d of 4000", longRead, shortRead)
	}
	if longAllocs > 12*shortAllocs {
		t.Errorf("40000 characters made %v allocations, 4000 made %v", longAllocs, shortAllocs)
	}
}

func TestOneLetterMatchesWholeWordsOnly(t *testing.T) {
	if got := MatchCount("a apple a", []string{"a"}); got != 2 {
		t.Errorf("a: %d", got)
	}
	if got := MatchCount("apple", []string{"ap"}); got != 1 {
		t.Errorf("ap: %d", got)
	}
}
