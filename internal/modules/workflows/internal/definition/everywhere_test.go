// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition_test

import (
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
)

const (
	everywhere = `{"kind":"command","command":"ticket","everywhere":true,"visibility":"private"}`
	eventCall  = `{"id":"c","kind":"call","url":"` + hookURL + `","body":"event"}`
	answerPost = `{"id":"a","kind":"post","text":"{{steps.c.reply}}","answer":true}`
)

// A copied command calls with its event and answers with the call's reply
// in the request; the definition says it works everywhere, privately.
func TestACommandWorksEverywhereAndAnswersFirst(t *testing.T) {
	raw := []byte(def(everywhere, eventCall, answerPost, `{"id":"w","kind":"wait","minutes":5}`))
	got := definition.Check(raw)
	if len(got.Problems) != 0 || !got.Everywhere {
		t.Fatalf("problems %+v, everywhere %v", got.Problems, got.Everywhere)
	}
	if on, visibility := definition.EverywhereOf(raw); !on || visibility != "private" {
		t.Errorf("EverywhereOf: %v %q", on, visibility)
	}
	if on, _ := definition.EverywhereOf([]byte(def(`{"kind":"command","command":"ticket"}`, answerPost))); on {
		t.Error("a channel's command works everywhere")
	}
}

func TestAnAnswerComesOnlyFirstAndOnlyEverywhere(t *testing.T) {
	command := `{"kind":"command","command":"ticket"}`
	cases := map[string]struct{ def, path string }{
		"a visibility of a channel's command": {def(`{"kind":"command","command":"ticket","visibility":"private"}`, eventCall), "/trigger/visibility"},
		"an answer of a channel's command":    {def(command, eventCall, answerPost), "/steps/1/answer"},
		"an answer after a wait":              {def(everywhere, `{"id":"w","kind":"wait","minutes":5}`, answerPost), "/steps/1/answer"},
		"a second answer":                     {def(everywhere, eventCall, answerPost, `{"id":"b","kind":"post","text":"x","answer":true}`), "/steps/2/answer"},
		"an answer in a branch": {
			def(everywhere, eventCall, `{"id":"if","kind":"condition","comparisons":[{"value":"{{steps.c.reply}}","op":"greater","operand":" "}],`+
				`"then":[`+answerPost+`]}`),
			"/steps/1/then/0/answer",
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got := definition.Check([]byte(c.def))
			if !slices.ContainsFunc(got.Problems, func(p definition.Problem) bool { return p.Path == c.path }) {
				t.Errorf("problems %+v, want one at %s", got.Problems, c.path)
			}
		})
	}
}
