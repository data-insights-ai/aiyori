// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// A long block is found by its last words too, at the block's place, and
// shown in part; empty blocks count for the place.
func TestALongBlockIsCutIntoPiecesOfItsPlace(t *testing.T) {
	x := indexOf("Plan", []string{"", strings.Repeat("überall ", 3000) + "zeppelin"})
	m, ok := x.Match(Found{Phrases: phrases([]string{"zeppelin"})})
	if !ok || m.Place != 1 || !strings.HasSuffix(m.Text, "zeppelin") || utf8.RuneCountInString(m.Text) > maxPiece {
		t.Errorf("match at %d, %d characters, %v", m.Place, utf8.RuneCountInString(m.Text), ok)
	}
	if x.Words["uberall"] != maxTimes || x.Words["plan"] != 1 {
		t.Errorf("words %v", x.Words)
	}
}

// A document of more words than an index may hold keeps the first ones.
func TestTheIndexStaysWithinItsBound(t *testing.T) {
	var b strings.Builder
	for a := range 'z' - 'a' + 1 {
		for i := range 9000 {
			b.WriteString(string('a'+a) + strings.Repeat(string('a'+rune(i%26)), 1+i%40) + string('a'+rune(i/26%26)) + string('a'+rune(i/676)) + " ")
		}
	}
	x := indexOf("Plan", []string{b.String()})
	size := 0
	for w, times := range x.Words {
		size += len(w) + 4 + 2*times
	}
	if size > maxWords || size < maxWords/2 || x.Words["plan"] != 1 {
		t.Errorf("%d bytes of words", size)
	}
}

func TestAPatternFindsAPhraseByTheStartsOfItsWords(t *testing.T) {
	x := indexOf("t", []string{"The release plan needs a B side"})
	for q, want := range map[string]bool{
		"rel pla": true, "release-plan": true, "plan release": false, "lease": false, "a b": true, "a b s": false, "n": false, "side": true,
	} {
		if _, ok := x.Match(Found{Phrases: phrases([]string{q})}); ok != want {
			t.Errorf("%q found %v, want %v", q, ok, want)
		}
	}
}
