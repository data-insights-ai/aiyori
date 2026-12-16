// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
)

// policy stores the default policy as change leaves it.
func (w *world) policy(change func(*workflows.Policy)) {
	w.t.Helper()
	p, err := w.store.Policy(context.Background())
	if err != nil {
		w.t.Fatal(err)
	}
	change(&p)
	from := p.Version
	p.Version++
	if err := w.store.SetPolicy(context.Background(), p, from); err != nil {
		w.t.Fatal(err)
	}
}

// A run past the policy's runs per hour is skipped.
func TestThePolicysRunsPerHourHold(t *testing.T) {
	w := newWorld(t)
	w.policy(func(p *workflows.Policy) { p.Limits.RunsPerHour = 1 })
	wf := w.create(commandPost)
	if _, err := w.runs.Start(w.as(w.member), wf.ID, "first"); err != nil {
		t.Fatal(err)
	}
	second, err := w.runs.Start(w.as(w.member), wf.ID, "second")
	if err != nil || second.State != workflows.RunSkipped || second.Error != workflows.ErrorPerHour {
		t.Errorf("the second run %s %s, %v; want skipped as perHour", second.State, second.Error, err)
	}
}

// The policy's failed runs in a row pause the workflow.
func TestThePolicysFailuresPauseTheWorkflow(t *testing.T) {
	w := newWorld(t)
	w.policy(func(p *workflows.Policy) { p.Limits.FailuresBeforePause = 2 })
	wf := w.create(fmt.Sprintf(failingStep, w.other))
	for i := range 2 {
		got, err := w.defs.Get(w.as(w.owner), wf.ID)
		if err != nil || !got.Enabled {
			t.Fatalf("before run %d: %+v %v", i, got, err)
		}
		if _, err := w.runs.Start(w.as(w.member), wf.ID, ""); err != nil {
			t.Fatal(err)
		}
		w.now = w.now.Add(time.Second)
		w.work()
	}
	if got, err := w.defs.Get(w.as(w.owner), wf.ID); err != nil || got.Enabled {
		t.Errorf("after two failed runs: %+v %v", got, err)
	}
}

// A step of a kind the policy no longer allows acts not: its run fails
// and the workflow pauses, as stepNotAllowed.
func TestAStepThePolicyNoLongerAllowsPausesTheWorkflow(t *testing.T) {
	w := newWorld(t)
	wf := w.create(commandPost)
	w.policy(func(p *workflows.Policy) { p.StepKinds = []string{"ask"} })
	started, err := w.runs.Start(w.as(w.member), wf.ID, "now")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	if d := w.run(started.ID); d.State != workflows.RunFailed || d.Error != workflows.ErrorNotAllowed {
		t.Errorf("run %s %s; want failed as stepNotAllowed", d.State, d.Error)
	}
	if len(w.chat.posted()) != 0 {
		t.Errorf("posted %v", w.chat.posted())
	}
	if got, err := w.defs.Get(w.as(w.owner), wf.ID); err != nil || got.Enabled {
		t.Errorf("the workflow %+v, %v; want it paused", got, err)
	}
}

// The policy's own retention empties run data in every channel, also
// where the channels keep their messages for good.
func TestThePolicysRetentionEmptiesRunData(t *testing.T) {
	w := newWorld(t)
	w.runs = runs.NewService(runs.Ports{
		Store: w.store, Definitions: w.defs, Chat: w.chat, Accounts: w.accounts, Audit: w.audit,
		Now:  func() time.Time { return w.now },
		Held: func(context.Context) (records.HeldScope, error) { return records.HeldScope{}, nil },
	})
	wf := w.create(commandPost)
	started, err := w.runs.Start(w.as(w.member), wf.ID, "deploy now")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	sweep := module.Retention{Now: w.now.Add(48 * time.Hour)}
	removed, err := w.runs.Retain(context.Background(), sweep)
	if err != nil || removed["workflowRunData"] != 0 || len(w.run(started.ID).Data) == 0 {
		t.Fatalf("without a period: removed %v, %v", removed, err)
	}
	w.policy(func(p *workflows.Policy) { p.RetentionDays = 3 })
	if removed, err := w.runs.Retain(context.Background(), sweep); err != nil || removed["workflowRunData"] != 0 {
		t.Fatalf("within 3 days: removed %v, %v", removed, err)
	}
	w.policy(func(p *workflows.Policy) { p.RetentionDays = 1 })
	removed, err = w.runs.Retain(context.Background(), sweep)
	if err != nil || removed["workflowRunData"] != 1 || len(w.run(started.ID).Data) != 0 {
		t.Errorf("after a day: removed %v, %v", removed, err)
	}
}
