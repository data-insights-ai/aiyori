// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// The hour's runs come back by themselves: a busy hour fails the runs
// that met it, however many, and the workflow stays enabled.
func TestABusyHourOfItsAgentPausesNoWorkflow(t *testing.T) {
	w := newWorld(t)
	w.chat.join(w.channel, w.bot)
	wf := w.assistantFlow("", "")
	for n := range 12 {
		started, err := w.runs.Start(w.as(w.member), wf.ID, "x")
		if err != nil {
			t.Fatal(err)
		}
		w.work()
		r := w.chat.woken()[n]
		w.chat.closeAnswer(r.ReplyID, "", chat.ProblemRateLimited)
		if err := w.runs.AnswerChanged(t.Context(), r.ReplyID); err != nil {
			t.Fatal(err)
		}
		w.work()
		if d := w.run(started.ID); d.State != workflows.RunFailed || d.Error != workflows.ErrorAgentLimit {
			t.Fatalf("run %d: %s %s", n, d.State, d.Error)
		}
	}
	got, err := w.defs.Get(w.as(w.owner), wf.ID)
	if err != nil || !got.Enabled {
		t.Errorf("enabled %v, paused for %q: %v", got.Enabled, got.PausedReason, err)
	}
}
