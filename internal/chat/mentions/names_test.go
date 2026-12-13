// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mentions_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
)

func TestAnotherChatsMentionsBecomeTokens(t *testing.T) {
	known := map[string]string{"ada": "id-ada", "gone.user": "id-gone", "ci-bot": "id-ci", "channel": "channel", "here": "here"}
	resolve := func(name string) (string, bool) {
		token, ok := known[strings.ToLower(name)]
		return token, ok
	}
	for text, want := range map[string]struct {
		out        string
		unresolved []string
	}{
		"hi @ada":                           {"hi <@id-ada>", nil},
		"@Ada, @gone.user. @ci-bot:":        {"<@id-ada>, <@id-gone>. <@id-ci>:", nil},
		"@ada_ thanks":                      {"<@id-ada>_ thanks", nil},
		"mail ada@example.org or x_@ada":    {"mail ada@example.org or x_@ada", nil},
		"`@ada` and\n\n    @ada\n":          {"`@ada` and\n\n    @ada\n", nil},
		"\\@ada stays":                      {"\\@ada stays", nil},
		"@channel @here @all":               {"<@channel> <@here> @all", []string{"all"}},
		"ask @devs and @nobody, then @devs": {"ask @devs and @nobody, then @devs", []string{"devs", "nobody"}},
		"no mention at all @":               {"no mention at all @", nil},
	} {
		out, unresolved := mentions.FromNames(text, resolve)
		if out != want.out || !slices.Equal(unresolved, want.unresolved) {
			t.Errorf("%q: %q %v, want %q %v", text, out, unresolved, want.out, want.unresolved)
		}
	}
}
