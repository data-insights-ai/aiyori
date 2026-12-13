// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package rules

import (
	"testing"
	"uuid"
)

func TestAMessageMatchesOnWholeWordsAPatternAndASender(t *testing.T) {
	sender := uuid.NewV7()
	words := Rule{Kind: KindMessage, Words: []string{"disk full", "größe"}}
	pattern := Rule{Kind: KindMessage, Pattern: `(?i)\bsev[12]\b`, SenderID: sender}
	file := Rule{Kind: KindFile}
	cases := []struct {
		rule   Rule
		text   string
		author uuid.UUID
		files  int
		want   bool
	}{
		{words, "Alert: DISK FULL on db-1", uuid.UUID{}, 0, true},
		{words, "the disk fullness check", uuid.UUID{}, 0, false},
		{words, "Die GRÖSSE stimmt", uuid.UUID{}, 0, false},
		{words, "die Größe stimmt nicht", uuid.UUID{}, 0, true},
		{pattern, "SEV1 in checkout", sender, 0, true},
		{pattern, "SEV1 in checkout", uuid.NewV7(), 0, false},
		{pattern, "sev10 is no severity", sender, 0, false},
		{file, "", uuid.UUID{}, 1, true},
		{file, "no file", uuid.UUID{}, 0, false},
	}
	for _, c := range cases {
		if got := c.rule.matches(c.text, c.author, c.files); got != c.want {
			t.Errorf("%+v on %q: %v, want %v", c.rule, c.text, got, c.want)
		}
	}
}

func TestWordsAreKeptLowercaseAndOnce(t *testing.T) {
	r, err := Rule{Name: " alerts ", Kind: KindMessage, Words: []string{"Alert", " alert ", "PAGE"}, Instruction: "Go."}.normalized()
	if err != nil || r.Name != "alerts" || len(r.Words) != 2 || r.Words[0] != "alert" || r.Words[1] != "page" {
		t.Errorf("normalized %+v %v", r, err)
	}
}
