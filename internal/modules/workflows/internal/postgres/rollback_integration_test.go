// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// A workflow deleted while a hold keeps its runs never triggers or
// fires again, even enabled once more: v0.5.0-rc.1 lists it as a
// disabled one after a rollback, and an admin there may turn it on.
func TestADeletedWorkflowNeverTriggers(t *testing.T) {
	pool, _ := testdb.New(t)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}), &workflowstest.Queue{}, &audittest.Recorder{})
	member := storedWorkflow(t, store, definition)
	timed := storedWorkflow(t, store, `{"trigger":{"kind":"schedule","everyMinutes":5},"steps":[{"id":"a","kind":"wait","minutes":1}]}`)
	scope := records.HeldScope{Channels: []uuid.UUID{member.ChannelID, timed.ChannelID}}
	held := func(context.Context) (records.HeldScope, error) { return scope, nil }
	for _, w := range []workflows.Workflow{member, timed} {
		if _, _, err := store.InsertRun(t.Context(), runOf(w, "member:1"), workflows.RunLimits{PerHour: 10, AtOnce: 10}); err != nil {
			t.Fatal(err)
		}
		if err := store.Delete(t.Context(), w.ID, held, workflows.Event{ChannelID: w.ChannelID, WorkflowID: w.ID}); err != nil {
			t.Fatal(err)
		}
		// As v0.5.0-rc.1 would on its admin's say.
		if _, err := pool.Pool().Exec(t.Context(), `UPDATE workflows.workflows SET enabled = true WHERE id = $1`, w.ID); err != nil {
			t.Fatal(err)
		}
	}
	here, err := store.Triggered(t.Context(), "member", member.ChannelID)
	if err != nil || len(here) != 0 {
		t.Errorf("triggered: %+v %v", here, err)
	}
	everywhere, err := store.TriggeredEverywhere(t.Context(), "member", uuid.UUID{}, 100)
	if err != nil || slices.ContainsFunc(everywhere, func(a workflows.Armed) bool { return a.ID == member.ID }) {
		t.Errorf("everywhere: %+v %v", everywhere, err)
	}
	fire := func(workflows.Workflow, time.Time, bool) (time.Time, []workflows.Start, error) {
		t.Error("a deleted workflow's schedule fired")
		return time.Time{}, nil, nil
	}
	if claimed, _, err := store.DueSchedule(t.Context(), runsAt, fire); err != nil || claimed {
		t.Errorf("due: %v %v", claimed, err)
	}
}

// A person's own workflow is not on the workspace's channel zero, whose
// rows v0.5.0-rc.1 counts against the workspace's workflows, and reads
// back without a channel.
func TestAPersonsWorkflowIsNotCountedAsTheWorkspaces(t *testing.T) {
	pool, _ := testdb.New(t)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}), &workflowstest.Queue{}, &audittest.Recorder{})
	w := workflows.Workflow{
		ID: uuid.NewV7(), Scope: workflows.ScopePerson, OwnerID: uuid.NewV7(), Name: "Mine", Enabled: true, Version: 1,
		Definition: []byte(definition), CreatedAt: runsAt, UpdatedAt: runsAt,
	}
	if err := store.Insert(t.Context(), w, 50, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	// v0.5.0-rc.1's CountChannelWorkflows for a workspace workflow.
	var n int
	err := pool.Pool().QueryRow(t.Context(), `SELECT count(*) FROM workflows.workflows WHERE channel_id = $1`, uuid.UUID{}).Scan(&n)
	if err != nil || n != 0 {
		t.Errorf("rc.1 counts %d of the workspace's: %v", n, err)
	}
	got, err := store.Workflow(t.Context(), w.ID)
	if err != nil || got.ChannelID != (uuid.UUID{}) || got.OwnerID != w.OwnerID {
		t.Errorf("read back: %+v %v", got, err)
	}
}
