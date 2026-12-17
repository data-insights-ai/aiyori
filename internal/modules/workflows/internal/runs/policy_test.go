// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/audit"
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
	err = w.store.SetPolicy(context.Background(), p, from)
	if err != nil {
		w.t.Fatal(err)
	}
}

// A run past the policy's runs per hour is skipped.
func TestThePolicysRunsPerHourHold(t *testing.T) {
	w := newWorld(t)
	w.policy(func(p *workflows.Policy) { p.Limits.RunsPerHour = 1 })
	wf := w.create(commandPost)
	_, err := w.runs.Start(w.as(w.member), wf.ID, "first")
	if err != nil {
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
		_, err = w.runs.Start(w.as(w.member), wf.ID, "")
		if err != nil {
			t.Fatal(err)
		}
		w.now = w.now.Add(time.Second)
		w.work()
	}
	got, err := w.defs.Get(w.as(w.owner), wf.ID)
	if err != nil || got.Enabled {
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
	d := w.run(started.ID)
	if d.State != workflows.RunFailed || d.Error != workflows.ErrorNotAllowed {
		t.Errorf("run %s %s; want failed as stepNotAllowed", d.State, d.Error)
	}
	if len(w.chat.posted()) != 0 {
		t.Errorf("posted %v", w.chat.posted())
	}
	got, err := w.defs.Get(w.as(w.owner), wf.ID)
	if err != nil || got.Enabled {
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
	removed, err = w.runs.Retain(context.Background(), sweep)
	if err != nil || removed["workflowRunData"] != 0 {
		t.Fatalf("within 3 days: removed %v, %v", removed, err)
	}
	w.policy(func(p *workflows.Policy) { p.RetentionDays = 1 })
	removed, err = w.runs.Retain(context.Background(), sweep)
	if err != nil || removed["workflowRunData"] != 1 || len(w.run(started.ID).Data) != 0 {
		t.Errorf("after a day: removed %v, %v", removed, err)
	}
}

// The policy's data per run holds at its value; one past it fails the
// run as dataLimit, at the step whose results would pass it, and the
// values it would add are not kept.
func TestThePolicysDataPerRunHolds(t *testing.T) {
	w := newWorld(t)
	wf := w.create(commandPost)
	text := strings.Repeat("x", 1200)
	first, err := w.runs.Start(w.as(w.member), wf.ID, text)
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	full := w.run(first.ID)
	size := workflows.DataSize(full.Data)
	if full.State != workflows.RunSucceeded || size < 1024 {
		t.Fatalf("unbounded run %s with %d bytes", full.State, size)
	}
	w.policy(func(p *workflows.Policy) { p.Limits.DataPerRun = size })
	at, err := w.runs.Start(w.as(w.member), wf.ID, text)
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	if d := w.run(at.ID); d.State != workflows.RunSucceeded {
		t.Errorf("at the limit: run %s %s", d.State, d.Error)
	}
	w.policy(func(p *workflows.Policy) { p.Limits.DataPerRun = size - 1 })
	actedBefore := w.audit.count(audit.WorkflowStepActed)
	past, err := w.runs.Start(w.as(w.member), wf.ID, text)
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	// The refused step posted before its results were refused: its effect
	// is audited like the step's before it.
	if n := w.audit.count(audit.WorkflowStepActed) - actedBefore; n != 2 {
		t.Errorf("past the limit: %d steps audited as acted; want 2", n)
	}
	d := w.run(past.ID)
	if d.State != workflows.RunFailed || d.Error != workflows.ErrorDataLimit || d.Position != "/steps/1" {
		t.Errorf("past the limit: run %s %s at %s; want failed as dataLimit at /steps/1", d.State, d.Error, d.Position)
	}
	if n := len(d.Steps); n == 0 || d.Steps[n-1].StepID != "more" || d.Steps[n-1].Error != workflows.ErrorDataLimit {
		t.Errorf("past the limit: steps %+v; want more failed as dataLimit", d.Steps)
	}
	if _, kept := d.Data["steps.more.message"]; kept {
		t.Errorf("past the limit: kept %v", d.Data)
	}
}

// Trigger values past the data per run fail the run before its first
// step.
func TestTriggerValuesPastTheDataPerRunFailTheRun(t *testing.T) {
	w := newWorld(t)
	wf := w.create(commandPost)
	text := strings.Repeat("x", 1200)
	w.policy(func(p *workflows.Policy) { p.Limits.DataPerRun = len(text) })
	early, err := w.runs.Start(w.as(w.member), wf.ID, text)
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	d := w.run(early.ID)
	if d.State != workflows.RunFailed || d.Error != workflows.ErrorDataLimit || len(d.Steps) != 0 {
		t.Errorf("trigger values past the limit: run %s %s, steps %+v", d.State, d.Error, d.Steps)
	}
}

// A step that acted and then failed as dataLimit keeps its effect id when
// its run is retried: what it posted is not posted again, however often
// the retry fails the same way.
func TestARetryAfterTheDataLimitPostsOnce(t *testing.T) {
	w := newWorld(t)
	wf := w.create(commandPost)
	text := strings.Repeat("x", 1200)
	first, err := w.runs.Start(w.as(w.member), wf.ID, text)
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	w.policy(func(p *workflows.Policy) { p.Limits.DataPerRun = workflows.DataSize(w.run(first.ID).Data) - 1 })
	before := len(w.chat.posted())
	past, err := w.runs.Start(w.as(w.member), wf.ID, text)
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	for i := range 2 {
		_, err := w.runs.Retry(w.as(w.owner), past.ID)
		if err != nil {
			t.Fatalf("retry %d: %v", i, err)
		}
		w.work()
	}
	d := w.run(past.ID)
	if d.State != workflows.RunFailed || d.Error != workflows.ErrorDataLimit {
		t.Errorf("after two retries: run %s %s; want failed as dataLimit", d.State, d.Error)
	}
	if n := len(w.chat.posted()) - before; n != 2 {
		t.Errorf("posted %d messages; want say and more once each", n)
	}
}
