// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package polls_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// create_poll's input becomes the poll message: its question the text,
// its modes as given, chat's defaults where left out.
func TestAToolsInputIsThePollMessage(t *testing.T) {
	closes := "2026-12-24T12:00:00+01:00"
	got, err := polls.ToolInput{
		Question: "Lunch?", Options: []string{"Pizza", "Sushi"}, Choice: polls.ChoiceMultiple, Votes: "final", Ballot: "open", ClosesAt: closes,
	}.Message()
	if err != nil {
		t.Fatal(err)
	}
	want, _ := time.Parse(time.RFC3339, closes)
	p := got.Poll
	if got.Markdown != "Lunch?" || p == nil || !p.Multiple || p.Votes != chat.VotesFinal || p.Ballot != chat.BallotOpen ||
		p.ClosesAt == nil || !p.ClosesAt.Equal(want) || p.RemindAt != nil || !slices.Equal(p.Options, []string{"Pizza", "Sushi"}) {
		t.Errorf("message %+v %+v", got, p)
	}
	plain, err := polls.ToolInput{Question: "Lunch?", Options: []string{"Pizza", "Sushi"}}.Message()
	if err != nil || plain.Poll.Multiple || plain.Poll.Votes != "" || plain.Poll.Ballot != "" {
		t.Errorf("defaults %+v, %v", plain.Poll, err)
	}
}

// A value outside a field's values is refused and named, never read as
// the default.
func TestAToolsInputRefusesUnknownValues(t *testing.T) {
	ok := polls.ToolInput{Question: "Lunch?", Options: []string{"Pizza", "Sushi"}}
	for field, in := range map[string]polls.ToolInput{
		"choice":   {Question: ok.Question, Options: ok.Options, Choice: "several"},
		"votes":    {Question: ok.Question, Options: ok.Options, Votes: "secret"},
		"ballot":   {Question: ok.Question, Options: ok.Options, Ballot: "sealed"},
		"closesAt": {Question: ok.Question, Options: ok.Options, ClosesAt: "tomorrow"},
		"remindAt": {Question: ok.Question, Options: ok.Options, RemindAt: "2026-12-24"},
		"question": {Question: "  ", Options: ok.Options},
	} {
		_, err := in.Message()
		if !errors.Is(err, chat.ErrInvalidInput) || !strings.Contains(err.Error(), field) {
			t.Errorf("%s: %v", field, err)
		}
	}
}

// The schema both tools offer holds the poll's limits and each field's
// values as an enumeration.
func TestTheToolsSchemaHoldsThePollsLimits(t *testing.T) {
	props := polls.ToolProperties()
	options, _ := props["options"].(map[string]any)
	items, _ := options["items"].(map[string]any)
	if options["maxItems"] != identity.MaxPollOptions || items["maxLength"] != polls.MaxOption {
		t.Errorf("options %v", options)
	}
	for field, want := range map[string][]string{
		"choice": {"single", "multiple"}, "votes": {"changeable", "final"}, "ballot": {"open", "anonymous"},
	} {
		p, _ := props[field].(map[string]any)
		if got, _ := p["enum"].([]string); !slices.Equal(got, want) {
			t.Errorf("%s: %v", field, p)
		}
	}
	if q, _ := props["question"].(map[string]any); q["maxLength"] != chat.MaxMarkdown {
		t.Errorf("question %v", q)
	}
}
