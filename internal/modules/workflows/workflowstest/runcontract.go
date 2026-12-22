// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

import (
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// RunStoreContract is what the fake and the postgres store both hold of
// the runs; enqueued returns the runs whose job was enqueued since it was
// last called.
func RunStoreContract(t *testing.T, open func(t *testing.T) (workflows.Store, func() []uuid.UUID)) {
	t.Run("a trigger starts one run, within the limits", func(t *testing.T) { s, q := open(t); runLimits(t, s, q) })
	t.Run("a run moves only from the state read", func(t *testing.T) { s, q := open(t); moving(t, s, q) })
	t.Run("a new version ends what an older one waited for", func(t *testing.T) { s, q := open(t); superseded(t, s, q) })
	t.Run("a confirmation holds for the version it is of", func(t *testing.T) { s, _ := open(t); confirmedAsAsked(t, s) })
	t.Run("a held run's job waits for its first move", func(t *testing.T) { s, q := open(t); heldRun(t, s, q) })
	t.Run("a waiting run wakes at its time", func(t *testing.T) { s, q := open(t); waking(t, s, q) })
	t.Run("a schedule fires once per time", func(t *testing.T) { s, _ := open(t); schedules(t, s) })
	t.Run("triggers find their workflows", func(t *testing.T) { s, _ := open(t); triggered(t, s) })
	t.Run("the round finds every workflow of a trigger", func(t *testing.T) { s, _ := open(t); triggeredEverywhere(t, s) })
	t.Run("a person's runs name them until they are erased", func(t *testing.T) { s, _ := open(t); people(t, s) })
	t.Run("an account's places outlive its workflow", func(t *testing.T) { s, _ := open(t); places(t, s) })
	t.Run("a workflow's account is stored until the workflow goes", func(t *testing.T) { s, _ := open(t); storedAccounts(t, s) })
	t.Run("open runs are counted by state", func(t *testing.T) { s, _ := open(t); openRuns(t, s) })
	t.Run("failures in a row count from the last enabling", func(t *testing.T) { s, _ := open(t); failuresSinceEnabled(t, s) })
	t.Run("ended runs' data expires, but what holds keep", func(t *testing.T) { s, _ := open(t); expiringData(t, s) })
	t.Run("a hold on a channel a person's own workflow acted in keeps its runs", func(t *testing.T) { s, _ := open(t); heldPersonRuns(t, s) })
	t.Run("a run whose data expired is not retried", func(t *testing.T) { s, _ := open(t); retryingExpired(t, s) })
	t.Run("a new owner ends the other versions' runs", func(t *testing.T) { s, q := open(t); newOwner(t, s, q) })
	t.Run("the round finds overdue and idle runs", func(t *testing.T) { s, q := open(t); overdue(t, s, q) })
	t.Run("a retry keeps the limits and the version", func(t *testing.T) { s, _ := open(t); retrying(t, s) })
	t.Run("what a step posted wakes its run", func(t *testing.T) { s, q := open(t); wakingSteps(t, s, q) })
	t.Run("what no open step posted wakes nothing", func(t *testing.T) { s, _ := open(t); wakingNothing(t, s) })
	t.Run("a step in an open branch is claimed and wakes its run", func(t *testing.T) { s, q := open(t); branchSteps(t, s, q) })
	t.Run("a step of a run that ended is found until it ends", func(t *testing.T) { s, _ := open(t); abandonedSteps(t, s) })
	t.Run("a step of a run retried after it was found stays", func(t *testing.T) { s, _ := open(t); retriedBetween(t, s) })
	t.Run("a retried step keeps its effect only once it acted", func(t *testing.T) { s, _ := open(t); reclaiming(t, s) })
	t.Run("a workspace workflow's runs count per channel", func(t *testing.T) { s, q := open(t); workspaceLimits(t, s, q) })
	t.Run("a workspace schedule starts a run per channel", func(t *testing.T) { s, q := open(t); workspaceSchedule(t, s, q) })
	t.Run("a workspace workflow's failures count per channel", func(t *testing.T) { s, _ := open(t); workspaceFailures(t, s) })
	t.Run("a workspace workflow pauses in one channel", func(t *testing.T) { s, _ := open(t); workspacePauses(t, s) })
	t.Run("a workspace workflow resumes in every channel", func(t *testing.T) { s, _ := open(t); workspaceResume(t, s) })
	t.Run("a workspace workflow resumes in one channel", func(t *testing.T) { s, _ := open(t); workspaceResumeIn(t, s) })
	t.Run("a workspace workflow knows when it resumed in a channel", func(t *testing.T) { s, _ := open(t); workspaceResumedIn(t, s) })
	t.Run("a pause from before a resume comes too late", func(t *testing.T) { s, _ := open(t); workspaceLatePause(t, s) })
	t.Run("a workspace workflow's account is found where it joined", func(t *testing.T) { s, _ := open(t); workspacePlaces(t, s) })
	t.Run("the busiest workflows count per channel", func(t *testing.T) { s, _ := open(t); busiest(t, s) })
}

// reclaiming: a retry claims a step that failed after it acted (dataLimit)
// with its effect id, so what it did is not done again; a step that failed
// otherwise gets the new one.
func reclaiming(t *testing.T, s workflows.Store) {
	for _, c := range []struct {
		code string
		kept bool
	}{{workflows.ErrorDataLimit, true}, {workflows.ErrorStepFailed, false}} {
		w := enabledWorkflow(t, s, memberDef)
		r, _, err := s.InsertRun(t.Context(), newRun(w, "member:1", runAt), workflows.RunLimits{PerHour: 10, AtOnce: 10})
		if err != nil {
			t.Fatal(err)
		}
		step := claiming(t, s, r)
		failedStep := step
		failedStep.State, failedStep.Error, failedStep.EndedAt = workflows.StepFailed, c.code, runAt.Add(time.Second)
		failed := r
		failed.State, failed.Error, failed.EndedAt, failed.UpdatedAt = workflows.RunFailed, c.code, runAt.Add(time.Second), runAt.Add(time.Second)
		if err := s.MoveRun(t.Context(), failed, r, []workflows.StepRun{failedStep}, workflows.RunEventOf(failed)); err != nil {
			t.Fatal(err)
		}
		next := failed
		next.State, next.Error, next.EndedAt, next.UpdatedAt = workflows.RunRunning, "", time.Time{}, runAt.Add(time.Minute)
		if _, err := s.RetryRun(t.Context(), next, failed, workflows.RunLimits{PerHour: 10, AtOnce: 10}); err != nil {
			t.Fatal(err)
		}
		again := step
		again.EffectID, again.StartedAt = uuid.NewV7(), runAt.Add(time.Minute)
		claimed, err := s.ClaimStep(t.Context(), r.ID, again)
		if err != nil || (claimed.EffectID == step.EffectID) != c.kept {
			t.Errorf("%s: claimed %+v, %v; the first effect kept: %v", c.code, claimed, err, c.kept)
		}
	}
}

var runAt = time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)

func enabledWorkflow(t *testing.T, s workflows.Store, def string) workflows.Workflow {
	t.Helper()
	w := workflows.Workflow{
		ID: uuid.NewV7(), Scope: workflows.ScopeChannel, ChannelID: uuid.NewV7(), OwnerID: uuid.NewV7(), Name: "Standup", Enabled: true,
		Version: 1, Definition: []byte(def), CreatedAt: runAt.Add(-time.Hour), UpdatedAt: runAt.Add(-time.Hour),
	}
	if err := s.Insert(t.Context(), w, 50, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	return w
}

const memberDef = `{"trigger":{"kind":"member"},"steps":[{"id":"a","kind":"wait","minutes":1}]}`

func newRun(w workflows.Workflow, key string, at time.Time) workflows.Run {
	return workflows.Run{
		ID: uuid.NewV7(), WorkflowID: w.ID, Version: w.Version, ChannelID: w.ChannelID, Trigger: "member", TriggerKey: key,
		Data: map[string]string{"trigger.member": "x"}, Position: "/steps/0", Deadline: at.Add(workflows.RunTimeout), CreatedAt: at, UpdatedAt: at,
	}
}

func runLimits(t *testing.T, s workflows.Store, enqueued func() []uuid.UUID) {
	w := enabledWorkflow(t, s, memberDef)
	l := workflows.RunLimits{PerHour: 3, AtOnce: 2}
	first, added, err := s.InsertRun(t.Context(), newRun(w, "member:1", runAt), l)
	if err != nil || !added || first.State != workflows.RunRunning {
		t.Fatalf("first: %+v %v %v", first, added, err)
	}
	once(t, s, w, first, l)
	second, _, err := s.InsertRun(t.Context(), newRun(w, "member:2", runAt.Add(time.Second)), l)
	if err != nil || second.State != workflows.RunRunning {
		t.Fatalf("second: %+v %v", second, err)
	}
	third, _, err := s.InsertRun(t.Context(), newRun(w, "member:3", runAt.Add(2*time.Second)), l)
	if err != nil || third.State != workflows.RunQueued {
		t.Errorf("past the runs at once: %+v %v", third, err)
	}
	fourth, _, err := s.InsertRun(t.Context(), newRun(w, "member:4", runAt.Add(3*time.Second)), l)
	if err != nil || fourth.State != workflows.RunSkipped || fourth.Error != workflows.ErrorPerHour || fourth.EndedAt.IsZero() {
		t.Errorf("past the runs per hour: %+v %v", fourth, err)
	}
	if got := enqueued(); !slices.Equal(got, []uuid.UUID{first.ID, second.ID}) {
		t.Errorf("enqueued %v", got)
	}
	queuedStarts(t, s, enqueued, first, third)
	pages(t, s, w, []workflows.Run{first, second, third, fourth})
}

// queuedStarts ends first: the queued run starts.
func queuedStarts(t *testing.T, s workflows.Store, enqueued func() []uuid.UUID, first, queued workflows.Run) {
	done := first
	done.State, done.Position, done.EndedAt, done.UpdatedAt = workflows.RunSucceeded, "", runAt.Add(time.Minute), runAt.Add(time.Minute)
	if err := s.MoveRun(t.Context(), done, first, nil, workflows.RunEventOf(done)); err != nil {
		t.Fatal(err)
	}
	got, err := s.Run(t.Context(), queued.ID)
	if err != nil || got.State != workflows.RunRunning {
		t.Errorf("the queued run: %+v %v", got, err)
	}
	if got := enqueued(); !slices.Equal(got, []uuid.UUID{queued.ID}) {
		t.Errorf("enqueued after the end: %v", got)
	}
}

// pages lists the workflow's four runs, the newest first, two at a time.
func pages(t *testing.T, s workflows.Store, w workflows.Workflow, runs []workflows.Run) {
	page, err := s.Runs(t.Context(), w.ID, uuid.UUID{}, uuid.UUID{}, 2)
	if err != nil || len(page) != 2 || page[0].ID != runs[3].ID || page[1].ID != runs[2].ID {
		t.Fatalf("newest first: %+v %v", page, err)
	}
	rest, err := s.Runs(t.Context(), w.ID, w.ChannelID, page[1].ID, 10)
	if err != nil || len(rest) != 2 || rest[0].ID != runs[1].ID {
		t.Errorf("the next page: %+v %v", rest, err)
	}
}

func moving(t *testing.T, s workflows.Store, enqueued func() []uuid.UUID) {
	w := enabledWorkflow(t, s, memberDef)
	r, _, err := s.InsertRun(t.Context(), newRun(w, "member:1", runAt), workflows.RunLimits{PerHour: 10, AtOnce: 10})
	if err != nil {
		t.Fatal(err)
	}
	enqueued()
	step := claiming(t, s, r)
	done := step
	done.State, done.EndedAt = workflows.StepSucceeded, runAt.Add(time.Minute)
	next := r
	next.Position, next.Data, next.UpdatedAt = "/steps/1", map[string]string{"steps.a.message": "m"}, runAt.Add(time.Minute)
	if err := s.MoveRun(t.Context(), next, r, []workflows.StepRun{done}, workflows.RunEventOf(next)); err != nil {
		t.Fatal(err)
	}
	if err := s.MoveRun(t.Context(), next, r, nil, workflows.RunEventOf(next)); !errors.Is(err, workflows.ErrConflict) {
		t.Errorf("a move from the state before: %v", err)
	}
	got, err := s.Run(t.Context(), r.ID)
	if err != nil || got.Position != "/steps/1" || got.Data["steps.a.message"] != "m" {
		t.Errorf("after the move: %+v %v", got, err)
	}
	steps, err := s.RunSteps(t.Context(), r.ID)
	if err != nil || len(steps) != 1 || steps[0].State != workflows.StepSucceeded || steps[0].EffectID != step.EffectID {
		t.Errorf("steps: %+v %v", steps, err)
	}
	if got := enqueued(); !slices.Equal(got, []uuid.UUID{r.ID}) {
		t.Errorf("enqueued %v", got)
	}
	failing(t, s, w, got)
}

// claiming claims the run's first step twice and another position once.
func claiming(t *testing.T, s workflows.Store, r workflows.Run) workflows.StepRun {
	step := workflows.StepRun{Path: "/steps/0", StepID: "a", Kind: "wait", State: workflows.StepRunning, EffectID: uuid.NewV7(), StartedAt: runAt}
	claimed, err := s.ClaimStep(t.Context(), r.ID, step)
	if err != nil || claimed.EffectID != step.EffectID {
		t.Fatalf("claim: %+v %v", claimed, err)
	}
	again := step
	again.EffectID = uuid.NewV7()
	claimed, err = s.ClaimStep(t.Context(), r.ID, again)
	if err != nil || claimed.EffectID != step.EffectID {
		t.Errorf("a second claim keeps the first effect id: %+v %v", claimed, err)
	}
	other := step
	other.Path = "/steps/1"
	if _, err := s.ClaimStep(t.Context(), r.ID, other); !errors.Is(err, workflows.ErrConflict) {
		t.Errorf("a claim of another position: %v", err)
	}
	return step
}

// failing fails the run, which counts, and gives the workflow its account
// once.
func failing(t *testing.T, s workflows.Store, w workflows.Workflow, r workflows.Run) {
	failed := r
	failed.State, failed.Error, failed.EndedAt = workflows.RunFailed, workflows.ErrorStepFailed, runAt.Add(2*time.Minute)
	if err := s.MoveRun(t.Context(), failed, r, nil, workflows.RunEventOf(failed)); err != nil {
		t.Fatal(err)
	}
	limited, _, err := s.InsertRun(t.Context(), newRun(w, "limited", runAt), workflows.RunLimits{PerHour: 10, AtOnce: 10})
	if err != nil {
		t.Fatal(err)
	}
	met := limited
	met.State, met.Error, met.EndedAt = workflows.RunFailed, workflows.ErrorAgentLimit, runAt.Add(3*time.Minute)
	if err := s.MoveRun(t.Context(), met, limited, nil, workflows.RunEventOf(met)); err != nil {
		t.Fatal(err)
	}
	n, err := s.FailedInARow(t.Context(), w.ID, w.ChannelID, 5)
	if err != nil || n != 1 {
		t.Errorf("failed in a row, a limit of its agent not counted: %d %v", n, err)
	}
	account, err := s.SetAccount(t.Context(), w.ID, uuid.NewV7())
	if err != nil {
		t.Fatal(err)
	}
	if kept, err := s.SetAccount(t.Context(), w.ID, uuid.NewV7()); err != nil || kept != account {
		t.Errorf("a second account: %v %v, want %v", kept, err, account)
	}
}

func waking(t *testing.T, s workflows.Store, enqueued func() []uuid.UUID) {
	w := enabledWorkflow(t, s, memberDef)
	r, _, err := s.InsertRun(t.Context(), newRun(w, "member:1", runAt), workflows.RunLimits{PerHour: 10, AtOnce: 10})
	if err != nil {
		t.Fatal(err)
	}
	waiting := r
	waiting.State, waiting.WaitUntil = workflows.RunWaiting, runAt.Add(time.Hour)
	if err := s.MoveRun(t.Context(), waiting, r, nil, workflows.RunEventOf(waiting)); err != nil {
		t.Fatal(err)
	}
	enqueued()
	if n, err := s.WakeRuns(t.Context(), runAt.Add(time.Minute), 10); err != nil || n != 0 {
		t.Errorf("before its time: %d %v", n, err)
	}
	if n, err := s.WakeRuns(t.Context(), runAt.Add(time.Hour), 10); err != nil || n != 1 {
		t.Errorf("at its time: %d %v", n, err)
	}
	got, err := s.Run(t.Context(), r.ID)
	if err != nil || got.State != workflows.RunRunning || !got.WaitUntil.IsZero() {
		t.Errorf("woken: %+v %v", got, err)
	}
	if got := enqueued(); !slices.Equal(got, []uuid.UUID{r.ID}) {
		t.Errorf("enqueued %v", got)
	}
}

// fired is a due time a schedule was given and whether it was current.
type fired struct {
	due     time.Time
	current bool
}

// firing is a workflows.Fire for w at now that records what it was given
// and starts a run of a current time.
func firing(t *testing.T, w workflows.Workflow, now time.Time, calls *[]fired) workflows.Fire {
	return func(got workflows.Workflow, due time.Time, current bool) (time.Time, []workflows.Start, error) {
		if got.ID != w.ID || got.Autonomy != w.Autonomy || got.PausedReason != w.PausedReason || got.LabelID != w.LabelID {
			t.Errorf("fired %+v, not %+v", got, w)
		}
		*calls = append(*calls, fired{due, current})
		if !current {
			return now.Add(5 * time.Minute), nil, nil
		}
		r := newRun(w, "schedule:"+due.Format(time.RFC3339), now)
		r.Trigger = "schedule"
		return now.Add(5 * time.Minute), []workflows.Start{{Run: r, Limits: workflows.RunLimits{PerHour: 10, AtOnce: 10}}}, nil
	}
}

// proposingSchedule is an enabled workflow on a schedule that proposes,
// not the default, so a schedule that loses its autonomy on the way to
// the engine shows.
func proposingSchedule(t *testing.T, s workflows.Store) workflows.Workflow {
	t.Helper()
	inserted := enabledWorkflow(t, s, `{"trigger":{"kind":"schedule","everyMinutes":5},"steps":[{"id":"a","kind":"wait","minutes":1}]}`)
	w := inserted
	w.Autonomy = identity.AutonomyPropose
	if err := s.Update(t.Context(), w, inserted, false, w.OwnerID, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	return w
}

func schedules(t *testing.T, s workflows.Store) {
	w := proposingSchedule(t, s)
	var calls []fired
	claimed, started, err := s.DueSchedule(t.Context(), runAt, nil, firing(t, w, runAt, &calls))
	if err != nil || claimed != w.ID || len(started) != 0 || len(calls) != 1 || calls[0].current {
		t.Fatalf("the first round sets the time: %v %+v %v %+v", claimed, started, err, calls)
	}
	early := runAt.Add(time.Minute)
	nothingDue(t, s, early, firing(t, w, early, &calls), "before the time")
	later := runAt.Add(5 * time.Minute)
	claimed, started, err = s.DueSchedule(t.Context(), later, nil, firing(t, w, later, &calls))
	if err != nil || claimed != w.ID || len(started) != 1 || started[0].State != workflows.RunRunning {
		t.Errorf("at the time: %v %+v %v", claimed, started, err)
	}
	if len(calls) != 2 || !calls[1].current {
		t.Errorf("calls %+v", calls)
	}
	nothingDue(t, s, later, firing(t, w, later, &calls), "again at the same time")
	failingSchedule(t, s, w, later.Add(5*time.Minute))
}

// failingSchedule: a schedule that fails to fire is named, stays due, and
// is left out where the caller skips it.
func failingSchedule(t *testing.T, s workflows.Store, w workflows.Workflow, at time.Time) {
	t.Helper()
	broken := errors.New("broken")
	fail := func(workflows.Workflow, time.Time, bool) (time.Time, []workflows.Start, error) {
		return time.Time{}, nil, broken
	}
	for range 2 {
		if id, _, err := s.DueSchedule(t.Context(), at, nil, fail); !errors.Is(err, broken) || id != w.ID {
			t.Errorf("a failing schedule: %v %v", id, err)
		}
	}
	if id, _, err := s.DueSchedule(t.Context(), at, []uuid.UUID{w.ID}, fail); err != nil || id != (uuid.UUID{}) {
		t.Errorf("skipped: %v %v", id, err)
	}
}

// nothingDue checks that a round at now claims no schedule.
func nothingDue(t *testing.T, s workflows.Store, now time.Time, fire workflows.Fire, when string) {
	t.Helper()
	claimed, _, err := s.DueSchedule(t.Context(), now, nil, fire)
	if err != nil || claimed != (uuid.UUID{}) {
		t.Errorf("%s: %v %v", when, claimed, err)
	}
}

// triggeredEverywhere pages through the enabled workflows of a trigger
// kind in every channel, by id.
func triggeredEverywhere(t *testing.T, s workflows.Store) {
	here := enabledWorkflow(t, s, memberDef)
	there := enabledWorkflow(t, s, memberDef)
	off := enabledWorkflow(t, s, memberDef)
	disabled := off
	disabled.Enabled, disabled.UpdatedAt = false, runAt
	if err := s.Update(t.Context(), disabled, off, false, off.OwnerID, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	everywhere, err := s.TriggeredEverywhere(t.Context(), "member", uuid.UUID{}, 1000)
	ids := make([]uuid.UUID, len(everywhere))
	for i, w := range everywhere {
		ids[i] = w.ID
	}
	if err != nil || !slices.Contains(ids, here.ID) || !slices.Contains(ids, there.ID) || slices.Contains(ids, off.ID) ||
		!slices.IsSortedFunc(ids, uuid.UUID.Compare) {
		t.Errorf("everywhere: %v %v", ids, err)
	}
	page, err := s.TriggeredEverywhere(t.Context(), "member", ids[0], 1)
	if err != nil || len(page) != 1 || page[0].ID != ids[1] {
		t.Errorf("the page after %v: %+v %v", ids[0], page, err)
	}
}

func triggered(t *testing.T, s workflows.Store) {
	here := enabledWorkflow(t, s, memberDef)
	place := uuid.NewV7()
	there := enabledWorkflow(t, s, `{"trigger":{"kind":"member","place":"`+place.String()+`"},"steps":[{"id":"a","kind":"wait","minutes":1}]}`)
	off := enabledWorkflow(t, s, memberDef)
	disabled := off
	disabled.Enabled, disabled.UpdatedAt = false, runAt
	if err := s.Update(t.Context(), disabled, off, false, off.OwnerID, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	for channel, want := range map[uuid.UUID]uuid.UUID{here.ChannelID: here.ID, place: there.ID} {
		got, err := s.Triggered(t.Context(), "member", channel)
		if err != nil || len(got) != 1 || got[0].ID != want {
			t.Errorf("in %v: %+v %v", channel, got, err)
		}
	}
	if got, err := s.Triggered(t.Context(), "member", off.ChannelID); err != nil || len(got) != 0 {
		t.Errorf("a disabled workflow: %+v %v", got, err)
	}
	if got, err := s.Triggered(t.Context(), "message", here.ChannelID); err != nil || len(got) != 0 {
		t.Errorf("another kind: %+v %v", got, err)
	}
	def, err := s.VersionOf(t.Context(), here.ID, 1)
	if err != nil || string(def) == "" {
		t.Errorf("version 1: %s %v", def, err)
	}
	if _, err := s.VersionOf(t.Context(), here.ID, 2); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("version 2: %v", err)
	}
}

// once starts the trigger of first again, which returns first.
func once(t *testing.T, s workflows.Store, w workflows.Workflow, first workflows.Run, l workflows.RunLimits) {
	again, added, err := s.InsertRun(t.Context(), newRun(w, first.TriggerKey, runAt), l)
	if err != nil || added || again.ID != first.ID {
		t.Errorf("the same trigger again: %+v %v %v", again, added, err)
	}
}
