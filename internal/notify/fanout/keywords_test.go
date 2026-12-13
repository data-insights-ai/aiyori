// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package fanout

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
)

func TestKeywordsMatchWholeWordsAndPhrases(t *testing.T) {
	ada, bob, carol := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	watching := []notify.Settings{
		{UserID: ada, Keywords: []string{"release notes"}},
		{UserID: bob, Keywords: []string{"deploy"}},
		{UserID: carol, Keywords: []string{"größe"}},
	}
	for text, want := range map[string][]uuid.UUID{
		"Who writes the Release  Notes?": {ada},
		"redeploy and deployment":        nil,
		"Deploy, then release.":          {bob},
		"Die GRÖSSE passt":               nil, // no folding beyond lower case
		"Die Größe passt":                {carol},
		"release, notes":                 {ada}, // words, not punctuation, are compared
	} {
		if got := matchKeywords(text, watching); !slices.Equal(got, want) {
			t.Errorf("%q matched %v, want %v", text, got, want)
		}
	}
}

func TestKeywordsAreLookedForInTheFirst16KiB(t *testing.T) {
	ada := uuid.NewV7()
	watching := []notify.Settings{{UserID: ada, Keywords: []string{"deploy"}}}
	padding := strings.Repeat("ä", preferences.MaxScanned/2) // two bytes each: exactly the limit
	if got := matchKeywords(padding+" deploy", watching); len(got) != 0 {
		t.Errorf("a keyword after the first %d bytes matched", preferences.MaxScanned)
	}
	if got := matchKeywords("deploy "+padding, watching); len(got) != 1 {
		t.Error("a keyword at the start did not match")
	}
}

// 500 watchers with 20 keywords each against a message at the limit: the
// index is looked up at most twice per word (the longest keyword has two
// words), however many watchers and keywords there are.
func TestKeywordMatchingStaysCheap(t *testing.T) {
	watching, text := keywordLoad()
	got, lookups := matchCounting(text, watching)
	if len(got) != 1 {
		t.Errorf("%d matched, want the one whose keyword is in the text", len(got))
	}
	_, starts, _ := preferences.Words(text)
	if lookups > 2*len(starts) {
		t.Errorf("%d lookups for %d words, want at most two per word", lookups, len(starts))
	}
	if _, few := matchCounting(text, watching[:1]); few != lookups {
		t.Errorf("one watcher took %d lookups, 500 took %d: the cost must not grow with watchers", few, lookups)
	}
}

func BenchmarkKeywordMatching(b *testing.B) {
	watching, text := keywordLoad()
	for b.Loop() {
		matchKeywords(text, watching)
	}
}

func keywordLoad() ([]notify.Settings, string) {
	watching := make([]notify.Settings, 500)
	for i := range watching {
		keywords := make([]string, preferences.MaxKeywords)
		for k := range keywords {
			keywords[k] = fmt.Sprintf("word%d topic%d", i, k)
		}
		watching[i] = notify.Settings{UserID: uuid.NewV7(), Keywords: keywords}
	}
	text := strings.Repeat("lorem ipsum dolor sit amet ", preferences.MaxScanned/27+1)
	tail := " word7 topic3"
	return watching, text[:preferences.MaxScanned-len(tail)] + tail
}
