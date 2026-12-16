// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// A pause and a failed run ask notify in their own transaction, and a
// change that is refused asks nothing.
func TestNoticesGoWithTheirChange(t *testing.T) {
	pool, store := open(t)
	w := storedWorkflow(t, store, definition)
	told := func(id uuid.UUID) int {
		t.Helper()
		var n int
		err := pool.Pool().QueryRow(t.Context(), "SELECT count(*) FROM outbox.outbox_entries WHERE topic = $1 AND payload->>'id' = $2",
			outbox.Notify, id.String()).Scan(&n)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	r, _, err := store.InsertRun(t.Context(), runOf(w, "member:1"), workflows.RunLimits{PerHour: 10, AtOnce: 10})
	if err != nil {
		t.Fatal(err)
	}
	failed := r
	failed.State, failed.Error, failed.EndedAt, failed.UpdatedAt = workflows.RunFailed, workflows.ErrorStepFailed, runsAt.Add(time.Minute), runsAt.Add(time.Minute)
	ev := workflows.RunEventOf(failed)
	ev.Notices = workflows.RunFailedNotice(w, workflows.ErrorStepFailed, failed.EndedAt)
	if err := store.MoveRun(t.Context(), failed, r, nil, ev); err != nil {
		t.Fatal(err)
	}
	paused := w
	paused.Enabled, paused.UpdatedAt = false, runsAt.Add(time.Minute)
	pev := workflows.Event{ChannelID: w.ChannelID, WorkflowID: w.ID, Notices: workflows.PausedNotice(w, workflows.PauseFailures, paused.UpdatedAt)}
	if err := store.Update(t.Context(), paused, w, false, uuid.UUID{}, pev); err != nil {
		t.Fatal(err)
	}
	if told(ev.Notices[0].ID) != 1 || told(pev.Notices[0].ID) != 1 {
		t.Errorf("the failed run's and the pause's requests: %d, %d", told(ev.Notices[0].ID), told(pev.Notices[0].ID))
	}
	stale := workflows.Event{ChannelID: w.ChannelID, WorkflowID: w.ID, Notices: workflows.PausedNotice(w, workflows.ErrorOwnerLost, paused.UpdatedAt)}
	if err := store.Update(t.Context(), paused, w, false, uuid.UUID{}, stale); err == nil {
		t.Fatal("a stale pause was stored")
	}
	if n := told(stale.Notices[0].ID); n != 0 {
		t.Errorf("a refused pause asked notify %d times", n)
	}
}
