// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// The step reads a poll's winner by chat's one rule (polls.Decide): a
// ballot that is not open names no winner, nor a tie, from fewer than
// three voters, as the record's decision does not.
func TestAPollStepNamesNoWinnerOfASecretBallotOfFewVoters(t *testing.T) {
	v := chat.PollView{
		Ballot:  "anonymous",
		Options: []chat.PollOption{{Label: "Pizza", Votes: 2}, {Label: "Sushi"}},
		Voters:  2,
	}
	values := map[string]string{}
	polled(values, "p.", v)
	if values["p.winner"] != "" || values["p.tie"] != "false" {
		t.Errorf("values %v, want no winner and no tie", values)
	}
	v.Ballot, values = chat.BallotOpen, map[string]string{}
	polled(values, "p.", v)
	if values["p.winner"] != "Pizza" {
		t.Errorf("an open ballot: %v, want Pizza", values)
	}
}
