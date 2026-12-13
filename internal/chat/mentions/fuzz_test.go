// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mentions

import (
	"strings"
	"testing"
)

// FuzzMarkdownMentions reads arbitrary Markdown as a post does. Its
// corpus is testdata/fuzz; go test -fuzz (make fuzz) explores further.
// No text panics the parser, and a text made safe from outside (Escape
// for a quote or a shared channel, Literal for an integration's text)
// mentions nobody, no group and not the channel, however it is built.
func FuzzMarkdownMentions(f *testing.F) {
	f.Fuzz(func(t *testing.T, markdown string) {
		for _, id := range Parse(markdown).People {
			if !strings.Contains(strings.ToLower(markdown), id.String()) {
				t.Fatalf("%q mentions %s, which it does not name", markdown, id)
			}
		}
		if got := Parse(Escape(markdown)); mentionsAny(got) {
			t.Fatalf("Escape(%q) = %q still mentions %+v", markdown, Escape(markdown), got)
		}
		if got := Parse(Literal(markdown)); mentionsAny(got) {
			t.Fatalf("Literal(%q) still mentions %+v", markdown, got)
		}
	})
}

func mentionsAny(s Set) bool { return len(s.People) > 0 || len(s.Groups) > 0 || s.Broadcast != "" }
