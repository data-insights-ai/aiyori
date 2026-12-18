// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package record

import (
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// A poll's decision that would not fit keeps its question and the option
// chosen whole and cuts the counts, marking the cut.
func TestAPollsDecisionCutsTheCountsFirst(t *testing.T) {
	question := strings.Repeat("q", 150)
	options := make([]chat.PollOption, 20)
	for i := range options {
		options[i] = chat.PollOption{Label: strconv.Itoa(i) + strings.Repeat("o", 78), Votes: i}
	}
	winner := options[19]
	got := pollText(question, winner, options)
	head := question + "\n→ " + winner.Label + "\n"
	if !strings.HasPrefix(got, head) || utf8.RuneCountInString(got) > maxText || !strings.HasSuffix(got, "…") {
		t.Errorf("text %q (%d characters), want the question and the winner whole, the counts cut", got, utf8.RuneCountInString(got))
	}
}
