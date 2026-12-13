// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package switches

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/data-insights-ai/aiyori/internal/module"
)

// queues is River's queues as a test has them: paused or not, by name.
type queues map[string]bool

func (q queues) QueueGet(_ context.Context, name string) (*rivertype.Queue, error) {
	out := &rivertype.Queue{Name: name}
	if q[name] {
		at := time.Unix(0, 0)
		out.PausedAt = &at
	}
	return out, nil
}

func (q queues) QueuePause(_ context.Context, name string, _ *river.QueuePauseOpts) error {
	q[name] = true
	return nil
}

func (q queues) QueueResume(_ context.Context, name string, _ *river.QueuePauseOpts) error {
	q[name] = false
	return nil
}

// records is switches.paused_queues as a test has it.
type records map[string]string

func (r records) Paused(context.Context) (map[string]bool, error) {
	out := map[string]bool{}
	for q := range r {
		out[q] = true
	}
	return out, nil
}

func (r records) Record(_ context.Context, queue, owner string) error {
	r[queue] = owner
	return nil
}

func (r records) Forget(_ context.Context, queue string) error {
	delete(r, queue)
	return nil
}

// A module switched off in the database has its queues paused and
// recorded, and resumed once it is on; a queue an operator paused stays
// paused through both; SWITCHED_OFF, one process's, pauses nothing.
func TestASwitchedOffModulesQueuesArePausedAndOnlyTheirsResumed(t *testing.T) {
	work := NewWork()
	for queue, owner := range map[string]string{"imports": "imports", "imports_held": "imports", "gifs": "gifs"} {
		if err := work.Queue(queue, owner); err != nil {
			t.Fatal(err)
		}
	}
	s, err := NewSet(nil, []module.Module{{Name: "imports"}, {Name: "gifs"}}, []string{"gifs"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	river, paused := queues{"imports_held": true}, records{}
	s.off = map[string]bool{"imports": true}
	if err := reconcile(t.Context(), river, s, paused, work); err != nil {
		t.Fatal(err)
	}
	if !river["imports"] || paused["imports"] != "imports" || paused["imports_held"] != "" || river["gifs"] {
		t.Errorf("switched off: queues %v, recorded %v", river, paused)
	}
	s.off = map[string]bool{}
	if err := reconcile(t.Context(), river, s, paused, work); err != nil {
		t.Fatal(err)
	}
	if river["imports"] || !river["imports_held"] || len(paused) != 0 {
		t.Errorf("switched on: queues %v, recorded %v", river, paused)
	}
}

// A queue is one module's: a second module's claim is refused.
func TestAQueueHasOneModule(t *testing.T) {
	work := NewWork()
	if err := work.Queue("deliveries", "integrations"); err != nil {
		t.Fatal(err)
	}
	if err := work.Queue("deliveries", "integrations"); err != nil {
		t.Errorf("the owner again: %v", err)
	}
	if err := work.Queue("deliveries", "shares"); err == nil {
		t.Error("two modules share a queue")
	}
}

// A switched-off module's periodic task's runs in the shared queue are
// snoozed, so they spend no attempt; its cleanup task and the core's jobs
// run.
func TestASwitchedOffModulesPeriodicTasksWait(t *testing.T) {
	registry, work := periodic.New(periodic.Options{Schema: "jobs", MaxAttempts: 3}), NewWork()
	err := work.Register(registry, "imports", func(r *periodic.Registry) {
		r.Every("imports.sweep", time.Hour, func(context.Context) error { return nil })
		r.Every("imports.forget", time.Hour, func(context.Context) error { return nil })
	}, "imports.forget")
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewSet(nil, []module.Module{{Name: "imports"}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.off = map[string]bool{"imports": true}
	hold := HoldBack(s, work).(rivertype.WorkerMiddleware)
	ran := 0
	run := func(context.Context) error { ran++; return nil }
	task := func(name string) *rivertype.JobRow {
		return &rivertype.JobRow{Queue: "default", Kind: "rho.periodic", EncodedArgs: []byte(`{"name":"` + name + `"}`)}
	}
	var snoozed *rivertype.JobSnoozeError
	if err := hold.Work(t.Context(), task("imports.sweep"), run); !errors.As(err, &snoozed) {
		t.Errorf("the task's run while switched off: %v", err)
	}
	if err := hold.Work(t.Context(), task("imports.forget"), run); err != nil || ran != 1 {
		t.Errorf("the cleanup while switched off: %v, ran %d", err, ran)
	}
	if err := hold.Work(t.Context(), &rivertype.JobRow{Queue: "outbox", Kind: "outbox.notify"}, run); err != nil || ran != 2 {
		t.Errorf("the core's job: %v, ran %d", err, ran)
	}
	s.off = map[string]bool{}
	if err := hold.Work(t.Context(), task("imports.sweep"), run); err != nil || ran != 3 {
		t.Errorf("the task's run once on: %v, ran %d", err, ran)
	}
}
