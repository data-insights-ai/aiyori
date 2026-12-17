// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wakes_test

import (
	"encoding/json/v2"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
)

// A wake is stored in a queued answer's job: its field names are what the
// jobs already queued carry, and its zero fields stay out.
func TestAWakeKeepsItsStoredForm(t *testing.T) {
	t.Parallel()
	item := uuid.MustParse("0190f5d6-0000-7000-8000-000000000001")
	got, err := json.Marshal(wakes.Wake{Kind: wakes.WakeFollowUp, ItemID: item, Instruction: "check", Depth: 1})
	want := `{"kind":"followUp","itemId":"0190f5d6-0000-7000-8000-000000000001","instruction":"check","depth":1}`
	if err != nil || string(got) != want {
		t.Fatalf("got %s, %v; want %s", got, err, want)
	}
}
