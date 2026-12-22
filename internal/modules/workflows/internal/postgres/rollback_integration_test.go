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
	if claimed, _, err := store.DueSchedule(t.Context(), runsAt, nil, fire); err != nil || claimed != (uuid.UUID{}) {
		t.Errorf("due: %v %v", claimed, err)
	}
}

// rc1Overview is v0.5.0-rc.1's AllWorkflows, the admins' overview.
const rc1Overview = `SELECT w.id, w.channel_id
FROM workflows.workflows w
JOIN workflows.versions v ON v.workflow_id = w.id AND v.version = w.version
WHERE w.id > $1::uuid
ORDER BY w.id
LIMIT 1000`

// A person's own workflow and its runs keep the person in channel_id:
// v0.5.0-rc.1's overview finds the row, but chat has no channel of that
// id, which rc.1 asks for first, so it neither shows nor touches it; nor
// is it on the workspace's channel zero, whose rows rc.1 counts against
// the workspace's workflows. This release reads both back without a
// channel.
func TestAPersonsWorkflowIsHiddenFromTheReleaseBefore(t *testing.T) {
	pool, _ := testdb.New(t)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}), &workflowstest.Queue{}, &audittest.Recorder{})
	ann := uuid.NewV7()
	w := workflows.Workflow{
		ID: uuid.NewV7(), Scope: workflows.ScopePerson, OwnerID: ann, Name: "Mine", Enabled: true, Version: 1,
		Definition: []byte(definition), CreatedAt: runsAt, UpdatedAt: runsAt,
	}
	if err := store.Insert(t.Context(), w, 50, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	r := runOf(w, "member:1")
	r.PersonID = ann
	if _, _, err := store.InsertRun(t.Context(), r, workflows.RunLimits{PerHour: 10, AtOnce: 10}); err != nil {
		t.Fatal(err)
	}
	db := pool.Pool()
	var channel uuid.UUID
	err := db.QueryRow(t.Context(), `SELECT channel_id FROM (`+rc1Overview+`) o WHERE o.id = $2`, uuid.UUID{}, w.ID).Scan(&channel)
	if err != nil || channel != ann {
		t.Fatalf("rc.1's overview: channel %v %v; want the person's id", channel, err)
	}
	var exists bool
	if err := db.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM chat.channels WHERE id = $1)`, channel).Scan(&exists); err != nil || exists {
		t.Errorf("a channel of the person's id: %v %v", exists, err)
	}
	var zero, runChannel int
	err = db.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM workflows.workflows WHERE channel_id = $1),
		(SELECT count(*) FROM workflows.runs WHERE id = $2 AND channel_id = $3)`, uuid.UUID{}, r.ID, ann).Scan(&zero, &runChannel)
	if err != nil || zero != 0 || runChannel != 1 {
		t.Errorf("on channel zero %d, the run on the person %d: %v", zero, runChannel, err)
	}
	got, err := store.Workflow(t.Context(), w.ID)
	if err != nil || got.ChannelID != (uuid.UUID{}) || got.OwnerID != ann {
		t.Errorf("read back: %+v %v", got, err)
	}
	run, err := store.Run(t.Context(), r.ID)
	if err != nil || run.ChannelID != (uuid.UUID{}) || run.PersonID != ann {
		t.Errorf("its run read back: %+v %v", run, err)
	}
}
