// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
)

// costs answers runs.Costs from a table.
type costs map[uuid.UUID]float64

func (c costs) WorkflowRunCosts(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]float64, error) {
	out := map[uuid.UUID]float64{}
	for _, id := range ids {
		if v, ok := c[id]; ok {
			out[id] = v
		}
	}
	return out, nil
}

// A run's history links each step to the message it posted, and tells
// the workflow's managers what its assistant steps cost; a member sees
// the links, not the cost.
func TestARunsHistoryLinksItsMessagesAndTellsManagersItsCost(t *testing.T) {
	w := newWorld(t)
	spent := costs{}
	w.runs = runs.NewService(runs.Ports{
		Store: w.store, Definitions: w.defs, Chat: w.chat, Accounts: w.accounts, Audit: w.audit, Reminders: w.reminders,
		Record: w.record, Now: func() time.Time { return w.now }, Costs: spent,
	})
	wf := w.create(commandPost)
	started, err := w.runs.Start(w.as(w.member), wf.ID, "hi")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	spent[started.ID] = 0.25
	posts := w.chat.posted()
	d := w.run(started.ID)
	if len(d.Steps) != 2 || d.Steps[0].MessageID() != posts[0].id || d.Steps[1].MessageID() != posts[1].id {
		t.Errorf("steps %+v, posts %+v", d.Steps, posts)
	}
	if d.CostUSD == nil || *d.CostUSD != 0.25 {
		t.Errorf("a manager's cost: %v", d.CostUSD)
	}
	list, _, err := w.runs.List(w.as(w.owner), wf.ID, uuid.UUID{}, 10)
	if err != nil || len(list) != 1 || list[0].CostUSD == nil || *list[0].CostUSD != 0.25 {
		t.Errorf("the manager's list: %+v %v", list, err)
	}
	got, err := w.runs.Get(w.as(w.member), started.ID)
	if err != nil || got.CostUSD != nil || got.Steps[0].MessageID() != posts[0].id {
		t.Errorf("a member's run: %+v %v", got, err)
	}
	waiting := workflows.StepRun{Kind: "post", State: workflows.StepRunning, EffectID: uuid.NewV7()}
	if waiting.MessageID() != (uuid.UUID{}) {
		t.Error("a step that has not posted links a message")
	}
}
