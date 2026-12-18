// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// A pause in a channel decided before an admin resumed the workflow there
// does not come back: a run's failures counted before the resume (outside
// any lock) and its pause written after the resume committed are refused,
// as the pause waits for the resume under the workflow's lock and then
// sees it.
func TestAPauseFromBeforeAResumeInTheChannelStaysGone(t *testing.T) {
	pool, store := open(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	w := workflows.Workflow{
		ID: uuid.NewV7(), Scope: workflows.ScopeWorkspace, LabelID: uuid.NewV7(), WrittenBy: uuid.NewV7(), AccountID: uuid.NewV7(),
		Name: "Report", Enabled: true, Version: 1, Definition: []byte(definition), CreatedAt: at, UpdatedAt: at,
	}
	if err := store.Insert(ctx, w, 50, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	channel := uuid.NewV7()
	_, err := store.PauseIn(ctx, w.ID, channel, workflows.PauseFailures, at, workflows.Event{})
	if err != nil {
		t.Fatal(err)
	}
	// An admin's resume under way, as the store's ResumeIn writes it.
	resuming := hold(t, pool)
	resumedAt := at.Add(time.Hour)
	_, err = resuming.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('workflow-runs:' || $1::uuid::text, 0))", w.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = resuming.Exec(ctx, "DELETE FROM workflows.channel_pauses WHERE workflow_id = $1 AND channel_id = $2", w.ID, channel)
	if err != nil {
		t.Fatal(err)
	}
	_, err = resuming.Exec(ctx, "INSERT INTO workflows.channel_resumes (workflow_id, channel_id, resumed_at) VALUES ($1, $2, $3)",
		w.ID, channel, resumedAt)
	if err != nil {
		t.Fatal(err)
	}
	var paused bool
	waitFor(t, pool, resuming, func() {
		// The failures counted before the resume.
		paused, err = store.PauseIn(ctx, w.ID, channel, workflows.PauseFailures, resumedAt.Add(-time.Minute), workflows.Event{})
	})
	if err != nil || paused {
		t.Errorf("the pause after the resume: %v %v", paused, err)
	}
	pausedIn, err := store.PausedIn(ctx, w.ID, channel)
	if err != nil || pausedIn {
		t.Errorf("paused in the channel: %v %v", pausedIn, err)
	}
}
