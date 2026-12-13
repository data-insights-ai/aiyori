// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mentions

import (
	"encoding/json/v2"
	"os"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// The web app's remarkMentions runs the same cases
// (web/src/features/chat/markdown/mentionTokens.test.tsx), so a token that notifies
// shows as a chip and one that shows as a chip notifies; IDs,
// which other modules read mentions with, reads them alike (a token in
// code mentions nobody).
func TestTokensCountWhereTheyStandAsWritten(t *testing.T) {
	raw, err := os.ReadFile("testdata/mention-tokens.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name      string         `json:"name"`
			Markdown  string         `json:"markdown"`
			People    []string       `json:"people"`
			Groups    []string       `json:"groups"`
			Broadcast chat.Broadcast `json:"broadcast"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil || len(fixture.Cases) < 20 {
		t.Fatalf("read %d cases: %v", len(fixture.Cases), err)
	}
	for _, c := range fixture.Cases {
		got := Parse(c.Markdown)
		people, groups := idStrings(got.People), idStrings(got.Groups)
		if p, g := IDs(c.Markdown); !slices.Equal(idStrings(p), c.People) || !slices.Equal(idStrings(g), c.Groups) {
			t.Errorf("%s: IDs(%q) = %v and %v, want %v and %v", c.Name, c.Markdown, p, g, c.People, c.Groups)
		}
		if !slices.Equal(people, c.People) || !slices.Equal(groups, c.Groups) || got.Broadcast != c.Broadcast {
			t.Errorf("%s: %q mentions %v, groups %v and %q, want %v, %v and %q", c.Name, c.Markdown, people, groups, got.Broadcast, c.People, c.Groups, c.Broadcast)
		}
	}
}

func idStrings(ids []uuid.UUID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.String())
	}
	return out
}

func TestParsingStopsAfterMaxParsedPeople(t *testing.T) {
	var text []byte
	for range maxParsed + 20 {
		text = append(text, "<@"+uuid.NewV7().String()+"> "...)
	}
	text = append(text, "<@channel>"...)
	if got := Parse(string(text)); len(got.People) != maxParsed || got.Broadcast != chat.BroadcastChannel {
		t.Errorf("parsed %d people and %q", len(got.People), got.Broadcast)
	}
}

func TestOfChannelReadsTokensAsPostDoes(t *testing.T) {
	for markdown, want := range map[string]bool{
		"deploy done <@channel>": true, "<@here> look": true, "`<@channel>` in code": false, "nobody": false,
	} {
		if got := OfChannel(markdown); got != want {
			t.Errorf("%q: %v", markdown, got)
		}
	}
}
