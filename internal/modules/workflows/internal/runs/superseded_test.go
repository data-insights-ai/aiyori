// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"errors"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// waitingTickets is a workflow an API key wrote, whose first run waits
// for its calls to be confirmed, and that run.
func (w *world) waitingTickets() (workflows.Workflow, uuid.UUID) {
	w.t.Helper()
	wf, err := w.defs.Create(key(w.owner), workflows.Request{
		Scope: workflows.ScopeChannel, ChannelID: w.channel, Name: "Tickets", Definition: []byte(ticketFlow),
	})
	if err != nil {
		w.t.Fatal(err)
	}
	w.received(wf, `{"ticket":"1"}`)
	run := w.onlyRun(wf)
	if run.State != workflows.RunWaiting {
		w.t.Fatalf("the run is %s", run.State)
	}
	return wf, run.ID
}

// anotherURL saves, with the owner's key, a version that calls another URL.
func (w *world) anotherURL(wf workflows.Workflow) workflows.Workflow {
	w.t.Helper()
	next, err := w.defs.Update(key(w.owner), wf.ID, workflows.Change{
		Version: wf.Version, Definition: []byte(strings.Replace(ticketFlow, "https://", "https://other.", 1)),
	})
	if err != nil || next.Version == wf.Version {
		w.t.Fatalf("version %d: %v", next.Version, err)
	}
	return next
}

// waitingFor are the versions whose calls wait for the owner.
func (w *world) waitingFor() []int {
	w.t.Helper()
	list, err := w.defs.Unconfirming(w.as(w.owner), uuid.UUID{}, time.Time{}, uuid.UUID{}, 10)
	if err != nil {
		w.t.Fatal(err)
	}
	out := make([]int, len(list))
	for i, u := range list {
		out[i] = u.Version
	}
	return out
}

// The owner confirms the version they saw: one saved between their
// reading and their click gets no standing pass.
func TestAVersionTheOwnerDidNotSeeIsNotConfirmed(t *testing.T) {
	w := newWorld(t)
	wf, _ := w.waitingTickets()
	next := w.anotherURL(wf)
	if _, err := w.defs.Confirm(w.as(w.owner), wf.ID, &wf.Version); !errors.Is(err, workflows.ErrStale) {
		t.Errorf("the version before: %v; want stale", err)
	}
	confirmed, err := w.defs.Confirmed(t.Context(), next, next.Version)
	if err != nil || confirmed {
		t.Errorf("the version nobody saw: confirmed %v, %v", confirmed, err)
	}
	if _, err := w.defs.Confirm(w.as(w.owner), wf.ID, &next.Version); err != nil {
		t.Errorf("the version they read again: %v", err)
	}
}

// A version replaced before it was confirmed can never be: its request
// goes from what waits for the owner and its run ends, sending nothing,
// while the new version waits as its own.
func TestANewVersionEndsWhatWaitedForTheOneBefore(t *testing.T) {
	w := newWorld(t)
	wf, run := w.waitingTickets()
	next := w.anotherURL(wf)
	w.work()
	if d := w.run(run); d.State != workflows.RunCanceled {
		t.Errorf("the run of the version before: %s %s; want canceled", d.State, d.Error)
	}
	if left := w.waitingFor(); len(left) != 0 {
		t.Errorf("versions %v wait for the owner", left)
	}
	w.received(next, `{"ticket":"2"}`)
	if left := w.waitingFor(); len(left) != 1 || left[0] != next.Version {
		t.Errorf("versions %v wait for the owner, want %d", left, next.Version)
	}
	if calls := w.integrations.Calls(); len(calls) != 0 {
		t.Errorf("calls %+v", calls)
	}
}
