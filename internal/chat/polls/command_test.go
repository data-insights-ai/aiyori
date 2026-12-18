// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package polls_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
)

// /poll's arguments are the question and the options, parted by "|",
// each trimmed; an empty part (a "|" at the end) is no option. The poll
// keeps chat's defaults: one choice, changeable, open.
func TestTheCommandPartsTheQuestionFromItsOptions(t *testing.T) {
	for args, want := range map[string][]string{
		"Lunch? | Pizza | Sushi":               {"Lunch?", "Pizza", "Sushi"},
		"  Where to meet?|Vienna |  Graz | ":   {"Where to meet?", "Vienna", "Graz"},
		"Release on **Friday**? | Yes | No | ": {"Release on **Friday**?", "Yes", "No"},
	} {
		got, err := polls.Command(args)
		if err != nil {
			t.Errorf("%q: %v", args, err)
			continue
		}
		p := got.Poll
		if p == nil || got.Markdown != want[0] || !slices.Equal(p.Options, want[1:]) ||
			p.Multiple || p.Votes != "" || p.Ballot != "" || p.ClosesAt != nil || p.RemindAt != nil || p.RecordsDecision != nil {
			t.Errorf("%q: %q %+v", args, got.Markdown, p)
		}
	}
}

// Without a question or with fewer than two options the command answers
// with its usage, as invalid input; the workspace's most options is
// chat's check when the poll is posted.
func TestTheCommandRefusesLessThanAQuestionAndTwoOptions(t *testing.T) {
	for _, args := range []string{"", "Lunch?", "Lunch? | Pizza", "Lunch? | Pizza | ", " | Pizza | Sushi", "|||"} {
		_, err := polls.Command(args)
		if !errors.Is(err, chat.ErrInvalidInput) || !errors.Is(err, polls.ErrUsage) {
			t.Errorf("%q: %v", args, err)
		}
	}
}
