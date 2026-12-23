// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// Each test below holds a transaction that is midway through a change of
// a workflow's runs, makes the store's operation wait for its lock
// (testdb.AwaitLockWait), commits, and checks that the operation saw the
// change: without its lock it would act on the state before.

var runsAt = time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)

// lockRuns takes the workflow's runs lock in tx, as the store does.
func lockRuns(t *testing.T, tx pgx.Tx, workflowID uuid.UUID) {
	t.Helper()
	if _, err := tx.Exec(t.Context(), "SELECT pg_advisory_xact_lock(hashtextextended('workflow-runs:' || $1::uuid::text, 0))", workflowID); err != nil {
		t.Fatal(err)
	}
}

// addRun inserts a run of w in state into tx.
func addRun(t *testing.T, tx pgx.Tx, w workflows.Workflow, key, state string) uuid.UUID {
	t.Helper()
	id := uuid.NewV7()
	_, err := tx.Exec(t.Context(), `INSERT INTO workflows.runs (id, workflow_id, version, channel_id, state, trigger, trigger_key, depth, data,
		position, deadline, created_at, updated_at) VALUES ($1, $2, 1, $3, $4, 'member', $5, 0, '{}', '/steps/0', $6, $7, $7)`,
		id, w.ID, w.ChannelID, state, key, runsAt.Add(workflows.RunTimeout), runsAt)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func storedWorkflow(t *testing.T, store *postgres.Store, def string) workflows.Workflow {
	t.Helper()
	w := workflow(uuid.NewV7(), "Runs")
	w.Definition = []byte(def)
	w.CreatedAt, w.UpdatedAt = runsAt.Add(-time.Hour), runsAt.Add(-time.Hour)
	if err := store.Insert(t.Context(), w, 50, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	return w
}

func runOf(w workflows.Workflow, key string) workflows.Run {
	return workflows.Run{
		ID: uuid.NewV7(), WorkflowID: w.ID, Version: 1, ChannelID: w.ChannelID, Trigger: "member", TriggerKey: key, Data: map[string]string{},
		Position: "/steps/0", Deadline: runsAt.Add(workflows.RunTimeout), CreatedAt: runsAt.Add(time.Second), UpdatedAt: runsAt.Add(time.Second),
	}
}

// waitFor runs op beside the held transaction, commits it once op waits
// for a lock, and returns once op is done.
func waitFor(t *testing.T, pool *pgxbackend.Pool, held pgx.Tx, op func()) {
	t.Helper()
	var done sync.WaitGroup
	done.Go(op)
	testdb.AwaitLockWait(t, pool, 1)
	if err := held.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	done.Wait()
}

// A run started while another start holds the workflow's lock counts
// that one: past the runs per hour it is skipped, past the runs at once
// queued.
func TestStartingAtOnceKeepsTheRunsLimits(t *testing.T) {
	for _, c := range []struct {
		name   string
		limits workflows.RunLimits
		want   workflows.RunState
	}{
		{"per hour", workflows.RunLimits{PerHour: 1, AtOnce: 10}, workflows.RunSkipped},
		{"at once", workflows.RunLimits{PerHour: 10, AtOnce: 1}, workflows.RunQueued},
	} {
		t.Run(c.name, func(t *testing.T) {
			pool, store := open(t)
			w := storedWorkflow(t, store, definition)
			other := hold(t, pool)
			lockRuns(t, other, w.ID)
			addRun(t, other, w, "member:1", "running")
			var got workflows.Run
			var err error
			waitFor(t, pool, other, func() { got, _, err = store.InsertRun(context.Background(), runOf(w, "member:2"), c.limits) })
			if err != nil || got.State != c.want {
				t.Errorf("a start beside another: %s %v; want %s", got.State, err, c.want)
			}
		})
	}
}

// A workspace workflow's start in one channel, beside a start in another
// that holds the workflow's lock, waits for it and counts only its own
// channel's runs: past that channel's runs at once it queues, while the
// other channel's run takes no place of it.
func TestAWorkspaceStartAtOnceCountsItsOwnChannel(t *testing.T) {
	pool, store := open(t)
	w := workspaceStored(t, store)
	one, two := uuid.NewV7(), uuid.NewV7()
	other := hold(t, pool)
	lockRuns(t, other, w.ID)
	addRun(t, other, w.InChannel(one), "member:1:"+one.String(), "running")
	l := workflows.RunLimits{PerHour: 10, AtOnce: 1}
	var inOne, inTwo workflows.Run
	var err error
	waitFor(t, pool, other, func() {
		r := runOf(w.InChannel(one), "member:2:"+one.String())
		inOne, _, err = store.InsertRun(context.Background(), r, l)
	})
	if err != nil || inOne.State != workflows.RunQueued {
		t.Errorf("in the same channel: %s %v; want queued", inOne.State, err)
	}
	inTwo, _, err = store.InsertRun(context.Background(), runOf(w.InChannel(two), "member:2:"+two.String()), l)
	if err != nil || inTwo.State != workflows.RunRunning {
		t.Errorf("in another channel: %s %v; want running", inTwo.State, err)
	}
}

// A schedule's round fires a workspace workflow, which has no owner, once
// per due time while another round holds it, and starts a run in each
// channel fire names, every one with its job.
func TestAWorkspaceScheduleFiresOncePerChannel(t *testing.T) {
	pool, store := open(t)
	w := workspaceStored(t, store)
	ctx := context.Background()
	if _, err := pool.Pool().Exec(ctx, "INSERT INTO workflows.schedules (workflow_id, version, due_at) VALUES ($1, 1, $2)", w.ID, runsAt); err != nil {
		t.Fatal(err)
	}
	channels := []uuid.UUID{uuid.NewV7(), uuid.NewV7()}
	fire := func(got workflows.Workflow, due time.Time, _ bool) (time.Time, []workflows.Start, error) {
		var starts []workflows.Start
		for _, c := range channels {
			r := runOf(got.InChannel(c), "schedule:"+due.Format(time.RFC3339)+":"+c.String())
			starts = append(starts, workflows.Start{Run: r, Limits: workflows.RunLimits{PerHour: 10, AtOnce: 10}})
		}
		return runsAt.Add(time.Hour), starts, nil
	}
	first := hold(t, pool)
	lockRuns(t, first, w.ID)
	var claimed uuid.UUID
	var started []workflows.Run
	var err error
	waitFor(t, pool, first, func() { claimed, started, err = store.DueSchedule(ctx, runsAt.Add(time.Minute), nil, fire) })
	if err != nil || claimed != w.ID || len(started) != 2 || started[0].ChannelID == started[1].ChannelID {
		t.Fatalf("fired: %v %+v %v", claimed, started, err)
	}
	if claimed, _, err := store.DueSchedule(ctx, runsAt.Add(time.Minute), nil, fire); err != nil || claimed != (uuid.UUID{}) {
		t.Errorf("again: %v %v", claimed, err)
	}
}

// workspaceStored is a stored workspace workflow on a schedule.
func workspaceStored(t *testing.T, store *postgres.Store) workflows.Workflow {
	t.Helper()
	w := workflows.Workflow{
		ID: uuid.NewV7(), Scope: workflows.ScopeWorkspace, LabelID: uuid.NewV7(), WrittenBy: uuid.NewV7(), Name: "Report " + uuid.NewV7().String()[28:],
		Enabled: true, Version: 1, Definition: []byte(`{"trigger":{"kind":"schedule","everyMinutes":60},"steps":[{"id":"a","kind":"wait","minutes":1}]}`),
		CreatedAt: runsAt.Add(-time.Hour), UpdatedAt: runsAt.Add(-time.Hour),
	}
	if err := store.Insert(t.Context(), w, 50, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	return w
}

// Two rounds at once fire a schedule's time once: the second waits for
// the first's lock and finds the time it fired moved on.
func TestTwoRoundsFireAScheduleOnce(t *testing.T) {
	pool, store := open(t)
	w := storedWorkflow(t, store, `{"trigger":{"kind":"schedule","everyMinutes":5},"steps":[{"id":"a","kind":"wait","minutes":1}]}`)
	ctx := context.Background()
	if _, err := pool.Pool().Exec(ctx, "INSERT INTO workflows.schedules (workflow_id, version, due_at) VALUES ($1, 1, $2)", w.ID, runsAt); err != nil {
		t.Fatal(err)
	}
	first := hold(t, pool)
	lockRuns(t, first, w.ID)
	if _, err := first.Exec(ctx, "UPDATE workflows.schedules SET due_at = $2 WHERE workflow_id = $1", w.ID, runsAt.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	fired := 0
	var claimed uuid.UUID
	var err error
	waitFor(t, pool, first, func() {
		claimed, _, err = store.DueSchedule(ctx, runsAt.Add(time.Minute), nil,
			func(workflows.Workflow, time.Time, bool) (time.Time, []workflows.Start, error) {
				fired++
				return runsAt.Add(10 * time.Minute), nil, nil
			})
	})
	if err != nil || claimed != (uuid.UUID{}) || fired != 0 {
		t.Errorf("the second round: claimed %v, fired %d, %v; want nothing", claimed, fired, err)
	}
}

// A claim of a step waits for a move of its run and finds it moved on,
// rather than claiming the position it left.
func TestAClaimWaitsForAMove(t *testing.T) {
	pool, store := open(t)
	w := storedWorkflow(t, store, definition)
	r, _, err := store.InsertRun(t.Context(), runOf(w, "member:1"), workflows.RunLimits{PerHour: 10, AtOnce: 10})
	if err != nil {
		t.Fatal(err)
	}
	moving := hold(t, pool)
	if _, err := moving.Exec(t.Context(), "UPDATE workflows.runs SET position = '/steps/1' WHERE id = $1", r.ID); err != nil {
		t.Fatal(err)
	}
	var claimErr error
	waitFor(t, pool, moving, func() {
		_, claimErr = store.ClaimStep(context.Background(), r.ID, workflows.StepRun{
			Path: "/steps/0", StepID: "a", Kind: "wait", State: workflows.StepRunning, EffectID: uuid.NewV7(), StartedAt: runsAt,
		})
	})
	if !errors.Is(claimErr, workflows.ErrConflict) {
		t.Errorf("a claim of the position the run left: %v; want a conflict", claimErr)
	}
}

// A cancel waits for a step that is moving the run and is then refused,
// rather than writing the run it read back over the step's.
func TestACancelWaitsForAStepInProgress(t *testing.T) {
	pool, store := open(t)
	w := storedWorkflow(t, store, definition)
	r, _, err := store.InsertRun(t.Context(), runOf(w, "member:1"), workflows.RunLimits{PerHour: 10, AtOnce: 10})
	if err != nil {
		t.Fatal(err)
	}
	step := hold(t, pool)
	moved := "UPDATE workflows.runs SET position = '/steps/1', updated_at = $2 WHERE id = $1"
	if _, err := step.Exec(t.Context(), moved, r.ID, runsAt.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	canceled := r
	canceled.State, canceled.EndedAt, canceled.UpdatedAt = workflows.RunCanceled, runsAt.Add(time.Minute), runsAt.Add(time.Minute)
	var cancelErr error
	waitFor(t, pool, step, func() {
		cancelErr = store.MoveRun(context.Background(), canceled, r, nil, workflows.RunEventOf(canceled))
	})
	if !errors.Is(cancelErr, workflows.ErrConflict) {
		t.Fatalf("a cancel read before the step: %v; want a conflict", cancelErr)
	}
	if got, err := store.Run(t.Context(), r.ID); err != nil || got.Position != "/steps/1" || got.State != workflows.RunRunning {
		t.Errorf("after both: %+v %v", got, err)
	}
}

// A run that ends while a start holds the workflow's lock waits for it
// and starts the run that start queued, which would otherwise stay
// queued with no run left to end.
func TestARunThatEndsBesideAStartStartsTheQueuedOne(t *testing.T) {
	pool, store := open(t)
	w := storedWorkflow(t, store, definition)
	r, _, err := store.InsertRun(t.Context(), runOf(w, "member:1"), workflows.RunLimits{PerHour: 10, AtOnce: 1})
	if err != nil {
		t.Fatal(err)
	}
	starting := hold(t, pool)
	lockRuns(t, starting, w.ID)
	queued := addRun(t, starting, w, "member:2", "queued")
	done := r
	done.State, done.Position, done.EndedAt, done.UpdatedAt = workflows.RunSucceeded, "", runsAt.Add(time.Minute), runsAt.Add(time.Minute)
	var endErr error
	waitFor(t, pool, starting, func() { endErr = store.MoveRun(context.Background(), done, r, nil, workflows.RunEventOf(done)) })
	if endErr != nil {
		t.Fatal(endErr)
	}
	if got, err := store.Run(t.Context(), queued); err != nil || got.State != workflows.RunRunning {
		t.Errorf("the run queued beside the end: %+v %v", got.State, err)
	}
}

// Deleting a workflow enqueues its account's retirement in the delete's
// transaction.
func TestADeleteRetiresTheAccountWithIt(t *testing.T) {
	pool, _ := testdb.New(t)
	q := &workflowstest.Queue{}
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}), q, &audittest.Recorder{})
	w := storedWorkflow(t, store, definition)
	account := uuid.NewV7()
	if _, err := store.SetAccount(t.Context(), w.ID, account); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(t.Context(), w.ID, workflowstest.NoHolds, workflows.Event{ChannelID: w.ChannelID, WorkflowID: w.ID}); err != nil {
		t.Fatal(err)
	}
	if got := q.Retired(); !slices.Equal(got, []workflowstest.Retirement{{AccountID: account, WorkflowID: w.ID}}) {
		t.Errorf("retired %v", got)
	}
}

// moveBeside holds a move of w's runs midway (its lock and a run's row),
// runs op beside it, and once op waits, has the move start a run of w,
// which checks w's row, then commits. Taken in another order, op and the
// move would each wait for the other.
func moveBeside(t *testing.T, pool *pgxbackend.Pool, w workflows.Workflow, run uuid.UUID, op func() error) {
	t.Helper()
	move := hold(t, pool)
	lockRuns(t, move, w.ID)
	if _, err := move.Exec(t.Context(), "UPDATE workflows.runs SET position = '/steps/1' WHERE id = $1", run); err != nil {
		t.Fatal(err)
	}
	var done sync.WaitGroup
	var opErr error
	done.Go(func() { opErr = op() })
	testdb.AwaitLockWait(t, pool, 1)
	addRun(t, move, w, "member:queued", "queued")
	if err := move.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	done.Wait()
	if opErr != nil {
		t.Fatalf("beside a move: %v", opErr)
	}
}

// A delete waits for a move of the workflow's runs before it locks the
// workflow or cascades to its runs.
func TestADeleteWaitsForAMoveOfItsRuns(t *testing.T) {
	pool, store := open(t)
	w := storedWorkflow(t, store, definition)
	r, _, err := store.InsertRun(t.Context(), runOf(w, "member:1"), workflows.RunLimits{PerHour: 10, AtOnce: 10})
	if err != nil {
		t.Fatal(err)
	}
	moveBeside(t, pool, w, r.ID, func() error {
		return store.Delete(context.Background(), w.ID, workflowstest.NoHolds, workflows.Event{ChannelID: w.ChannelID, WorkflowID: w.ID})
	})
	if _, err := store.Workflow(t.Context(), w.ID); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("after the delete: %v", err)
	}
}

// An erasure waits for a move of the runs of every workflow it changes
// before it locks their rows.
func TestAnErasureWaitsForAMoveOfTheRunsItChanges(t *testing.T) {
	pool, store := open(t)
	w := storedWorkflow(t, store, definition)
	run := runOf(w, "member:1")
	run.Data = map[string]string{"trigger.member": w.OwnerID.String()}
	r, _, err := store.InsertRun(t.Context(), run, workflows.RunLimits{PerHour: 10, AtOnce: 10})
	if err != nil {
		t.Fatal(err)
	}
	moveBeside(t, pool, w, r.ID, func() error {
		_, _, err := store.ErasePerson(context.Background(), w.OwnerID, runsAt.Add(time.Hour), workflowstest.NoHolds)
		return err
	})
	if got, err := store.RunsOf(t.Context(), w.OwnerID); err != nil || len(got) != 0 {
		t.Errorf("after the erasure: %d runs name the person, %v", len(got), err)
	}
}

// The retirement's check waits for its workflow's account being stored:
// an account whose storing commits meanwhile is seen as the workflow's,
// and one whose storing rolls back as not.
func TestHasAccountWaitsForTheAccountBeingStored(t *testing.T) {
	for name, commits := range map[string]bool{"committed": true, "rolled back": false} {
		t.Run(name, func(t *testing.T) {
			pool, store := open(t)
			w := storedWorkflow(t, store, definition)
			account := uuid.NewV7()
			other := hold(t, pool)
			if _, err := other.Exec(t.Context(), "UPDATE workflows.workflows SET account_id = $2 WHERE id = $1", w.ID, account); err != nil {
				t.Fatal(err)
			}
			var has bool
			var err error
			var done sync.WaitGroup
			done.Go(func() { has, err = store.HasAccount(context.Background(), w.ID, account) })
			testdb.AwaitLockWait(t, pool, 1)
			end := other.Commit
			if !commits {
				end = other.Rollback
			}
			if err := end(t.Context()); err != nil {
				t.Fatal(err)
			}
			done.Wait()
			if err != nil || has != commits {
				t.Errorf("has %v %v; want %v", has, err, commits)
			}
		})
	}
}

// The check holds only its workflow's row: a change of another workflow
// under way does not hold it up.
func TestHasAccountIgnoresOtherWorkflows(t *testing.T) {
	pool, store := open(t)
	w := storedWorkflow(t, store, definition)
	unrelated := storedWorkflow(t, store, definition)
	other := hold(t, pool)
	if _, err := other.Exec(t.Context(), "UPDATE workflows.workflows SET account_id = $2 WHERE id = $1", unrelated.ID, uuid.NewV7()); err != nil {
		t.Fatal(err)
	}
	// The deadline only catches a hang: the check waits for no lock here.
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	has, err := store.HasAccount(ctx, w.ID, uuid.NewV7())
	if err != nil || has {
		t.Errorf("has %v %v; want false without waiting for the other workflow", has, err)
	}
	if err := other.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// A hold that commits while the sweep waits for chat's holds lock keeps
// what it covers: the sweep reads the holds only once it holds the lock.
func TestTheSweepSeesAHoldThatCommitsWhileItWaits(t *testing.T) {
	pool, store := open(t)
	w := storedWorkflow(t, store, definition)
	r, _, err := store.InsertRun(t.Context(), runOf(w, "member:1"), workflows.RunLimits{PerHour: 10, AtOnce: 10})
	if err != nil {
		t.Fatal(err)
	}
	done := r
	done.State, done.Data = workflows.RunSucceeded, map[string]string{"trigger.text": "kept"}
	done.EndedAt, done.UpdatedAt = runsAt.Add(time.Minute), runsAt.Add(time.Minute)
	if err := store.MoveRun(t.Context(), done, r, nil, workflows.RunEventOf(done)); err != nil {
		t.Fatal(err)
	}
	// The hold being placed holds chat's holds lock until it commits.
	placing := hold(t, pool)
	if _, err := placing.Exec(t.Context(), "SELECT pg_advisory_xact_lock(hashtextextended('chat.holds', 0))"); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var holds records.HeldScope
	held := func(context.Context) (records.HeldScope, error) {
		mu.Lock()
		defer mu.Unlock()
		return holds, nil
	}
	var n int
	var serr error
	var sweep sync.WaitGroup
	sweep.Go(func() {
		n, serr = store.ExpireRunData(context.Background(), records.Expiry{Before: runsAt.Add(time.Hour)}, held, 10)
	})
	testdb.AwaitLockWait(t, pool, 1)
	mu.Lock()
	holds = records.HeldScope{Channels: []uuid.UUID{w.ChannelID}}
	mu.Unlock()
	if err := placing.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	sweep.Wait()
	got, err := store.Run(t.Context(), r.ID)
	if serr != nil || n != 0 || err != nil || len(got.Data) == 0 {
		t.Errorf("the sweep emptied %d runs (%v); the run's data %v, %v; want it kept by the hold", n, serr, got.Data, err)
	}
}

// A confirmation waits for a write of the workflow midway, and then finds
// the version it is of replaced: it never confirms the one just written.
func TestAConfirmationSeesTheVersionWrittenMeanwhile(t *testing.T) {
	pool, store := open(t)
	w := storedWorkflow(t, store, `{"trigger":{"kind":"member"},"steps":[{"id":"a","kind":"wait","minutes":1}]}`)
	ctx := context.Background()
	for _, asked := range []bool{false, true} {
		first := hold(t, pool)
		lockRuns(t, first, w.ID)
		if _, err := first.Exec(ctx, "INSERT INTO workflows.versions (workflow_id, version, definition, created_at) VALUES ($1, $2, '{}', $3)",
			w.ID, w.Version+1, runsAt); err != nil {
			t.Fatal(err)
		}
		if _, err := first.Exec(ctx, "UPDATE workflows.workflows SET version = $2 WHERE id = $1", w.ID, w.Version+1); err != nil {
			t.Fatal(err)
		}
		var err error
		waitFor(t, pool, first, func() {
			err = store.Confirm(ctx, workflows.Confirmation{WorkflowID: w.ID, Version: w.Version, By: w.OwnerID, At: runsAt, Asked: asked})
		})
		if !errors.Is(err, workflows.ErrStale) {
			t.Errorf("asked %v: %v; want stale", asked, err)
		}
		w.Version++
		by, err := store.ConfirmedBy(ctx, w.ID, w.Version)
		if err != nil || len(by) != 0 {
			t.Errorf("the version written meanwhile is confirmed by %v, %v", by, err)
		}
	}
}
