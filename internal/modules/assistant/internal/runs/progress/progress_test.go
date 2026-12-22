// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package progress_test

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs/progress"
)

// Only a call that did not begin still runs as its decision says: one that
// began may have run, and one with a result did.
func TestOnlyACallThatDidNotBeginIsUndecided(t *testing.T) {
	yes := uuid.NewV7()
	call := []runs.ToolCall{{ID: "1", Name: "react"}}
	open := []runs.Turn{{Calls: call}}
	answered := []runs.Turn{{Calls: call, Results: []runs.ToolResult{{CallID: "1"}}}}
	for name, tc := range map[string]struct {
		kept                  progress.Kept
		undecided, unanswered bool
	}{
		"taken, not begun":     {progress.Kept{Confirmation: yes, Turns: open}, true, true},
		"begun":                {progress.Kept{Confirmation: yes, Turns: open, Began: true}, false, true},
		"run":                  {progress.Kept{Confirmation: yes, Turns: answered}, false, false},
		"of another decision":  {progress.Kept{Confirmation: uuid.NewV7(), Turns: open}, false, true},
		"nothing asked so far": {progress.Kept{Confirmation: yes}, false, false},
	} {
		if undecided, unanswered := tc.kept.Undecided(yes), tc.kept.Unanswered(); undecided != tc.undecided || unanswered != tc.unanswered {
			t.Errorf("%s: undecided %v, unanswered %v", name, undecided, unanswered)
		}
	}
}

// StoredBytes measures a value as PostgreSQL prints its jsonb.
func TestStoredBytesCountsTheSpacesOfJSONB(t *testing.T) {
	got := progress.StoredBytes(map[string]any{"a": []int{1, 2}})
	if want := len(`{"a": [1, 2]}`); got != want {
		t.Errorf("%d bytes, want %d", got, want)
	}
}
