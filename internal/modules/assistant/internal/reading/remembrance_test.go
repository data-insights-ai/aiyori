// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reading

import (
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// What a run remembers takes at most a share of its budget: the oldest
// entries go first, then the notes, and nothing remembered sends no part.
func TestTheRemembranceFitsItsShareOfTheBudget(t *testing.T) {
	long := strings.Repeat("x", 400)
	r := Remembrance{Notes: []string{long}}
	for range 20 {
		r.Record = append(r.Record, recordItem{Kind: "decision", Text: long, Message: "m"})
	}
	newest := r.Record[0]
	got := r.Within(4000)
	if got.Tokens() > 4000/rememberShare || len(got.Record) == 0 || got.Record[0] != newest || len(got.Notes) != 1 {
		t.Errorf("%d tokens, %d entries, %d notes", got.Tokens(), len(got.Record), len(got.Notes))
	}
	if got := r.Within(40); got.Tokens() > 10 && (len(got.Record) > 0 || len(got.Notes) > 0) {
		t.Errorf("a tiny budget keeps %+v", got)
	}
	if (Remembrance{}).Parts() != nil || (Remembrance{}).Tokens() != 0 {
		t.Error("an empty remembrance sends a part")
	}
}

// An entry in effect that no person confirmed names what wrote it, a
// closed poll as an assistant or a workflow, so the model never takes it
// for the people's word; a person's confirmed entry names nothing.
func TestAnUnconfirmedEntryNamesWhatWroteIt(t *testing.T) {
	entries := []memory.Entry{
		{Kind: memory.KindDecision, Text: "Graz", State: memory.StateProposed, Acting: true, By: memory.By{Kind: memory.ByPoll}},
		{Kind: memory.KindDecision, Text: "Friday", State: memory.StateProposed, Acting: true, By: memory.By{Kind: memory.ByWorkflow}},
		{Kind: memory.KindDecision, Text: "Go", State: memory.StateConfirmed, By: memory.By{Kind: memory.ByPoll}},
	}
	got := Record(entries, runs.Roster{})
	if got[0].By != "poll" || got[1].By != "workflow" || got[2].By != "" || !got[2].Confirmed {
		t.Errorf("record %+v", got)
	}
}
