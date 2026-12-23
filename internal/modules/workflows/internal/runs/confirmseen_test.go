// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

// checkConfirmed checks whether wf's version may call without asking.
func (w *world) checkConfirmed(wf workflows.Workflow, want bool) {
	w.t.Helper()
	got, err := w.defs.Confirmed(w.t.Context(), wf, wf.Version)
	if err != nil || got != want {
		w.t.Errorf("version %d confirmed %v, %v; want %v", wf.Version, got, err, want)
	}
}

// A version is 1 or more: 0 is refused, never taken for the current one.
func TestAVersionBelowOneConfirmsNothing(t *testing.T) {
	w := newWorld(t)
	wf, _ := w.waitingTickets()
	for _, v := range []int{0, -1} {
		if _, err := w.defs.Confirm(w.as(w.owner), wf.ID, &v); !errors.Is(err, workflows.ErrInvalidInput) {
			t.Errorf("version %d: %v; want invalid", v, err)
		}
	}
	w.checkConfirmed(wf, false)
}

// A client that names no version confirms the one its person was asked
// about, and again without harm.
func TestAConfirmationWithoutAVersionIsOfTheOneAskedAbout(t *testing.T) {
	w := newWorld(t)
	wf, _ := w.waitingTickets()
	for range 2 {
		if _, err := w.defs.Confirm(w.as(w.owner), wf.ID, nil); err != nil {
			t.Fatal(err)
		}
	}
	w.checkConfirmed(wf, true)
}

// Without a version, a yes holds for nothing the person was not asked
// about, nor where they may have read an earlier version's request: that
// one stays in question until a version is confirmed by its number.
func TestAConfirmationWithoutAVersionIsNeverOfAnUnseenOne(t *testing.T) {
	w := newWorld(t)
	first, _ := w.waitingTickets()
	second := w.anotherURL(first)
	if _, err := w.defs.Confirm(w.as(w.owner), first.ID, nil); !errors.Is(err, workflows.ErrUnseen) {
		t.Errorf("a version nobody was asked about: %v; want unseen", err)
	}
	w.received(second, `{"ticket":"2"}`)
	if _, err := w.defs.Confirm(w.as(w.owner), first.ID, nil); !errors.Is(err, workflows.ErrUnseen) || !errors.Is(err, workflows.ErrConflict) {
		t.Errorf("asked about both: %v; want unseen, a conflict", err)
	}
	w.checkConfirmed(second, false)
	if _, err := w.defs.Confirm(w.as(w.owner), first.ID, &second.Version); err != nil {
		t.Fatal(err)
	}
	w.checkConfirmed(second, true)
	third, err := w.defs.Update(key(w.owner), first.ID, workflows.Change{Version: second.Version, Definition: []byte(ticketFlow)})
	if err != nil {
		t.Fatal(err)
	}
	w.received(third, `{"ticket":"3"}`)
	if _, err := w.defs.Confirm(w.as(w.owner), first.ID, nil); err != nil {
		t.Errorf("asked about the third alone: %v", err)
	}
	w.checkConfirmed(third, true)
}

// writtenBetween is a store in which a write lands after the service read
// the workflow and before it stores the confirmation.
type writtenBetween struct {
	*workflowstest.Store
	write func()
}

func (s writtenBetween) Confirm(ctx context.Context, c workflows.Confirmation) error {
	s.write()
	return s.Store.Confirm(ctx, c)
}

// A write that lands between the person's click and the confirmation's
// commit is not confirmed, whether the client named a version or not.
func TestAWriteBetweenReadAndConfirmationIsNotConfirmed(t *testing.T) {
	for name, named := range map[string]bool{"with a version": true, "without": false} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			wf, _ := w.waitingTickets()
			var next workflows.Workflow
			defs := workflows.NewService(workflows.Ports{
				Store: writtenBetween{w.store, func() { next = w.anotherURL(wf) }}, Chat: w.chat, Accounts: w.accounts, Audit: w.audit,
				Now: func() time.Time { return w.now }, Integrations: w.integrations,
			})
			var version *int
			if named {
				version = &wf.Version
			}
			if _, err := defs.Confirm(w.as(w.owner), wf.ID, version); !errors.Is(err, workflows.ErrStale) {
				t.Errorf("%v; want stale", err)
			}
			w.checkConfirmed(next, false)
			w.checkConfirmed(wf, false)
		})
	}
}
