// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

// What a store keeps of workspace workflows (docs/explanation/workflows.md, "A label as a
// place"): their runs, limits and pauses count per labeled channel.

import (
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// workspaceWorkflow is an enabled workspace workflow of a new label.
func workspaceWorkflow(t *testing.T, s workflows.Store, def string) workflows.Workflow {
	t.Helper()
	w := workflows.Workflow{
		ID: uuid.NewV7(), Scope: workflows.ScopeWorkspace, LabelID: uuid.NewV7(), WrittenBy: uuid.NewV7(), AccountID: uuid.NewV7(),
		Name: "Report " + uuid.NewV7().String()[28:], Enabled: true, Version: 1, Definition: []byte(def),
		CreatedAt: runAt.Add(-time.Hour), UpdatedAt: runAt.Add(-time.Hour),
	}
	if err := s.Insert(t.Context(), w, 50, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	return w
}

// workspaceLimits: each labeled channel has its own runs at once and per
// hour, and a run that ends starts the queued one of its own channel.
func workspaceLimits(t *testing.T, s workflows.Store, enqueued func() []uuid.UUID) {
	w := workspaceWorkflow(t, s, memberDef)
	one, two := uuid.NewV7(), uuid.NewV7()
	insert := inChannel(t, s, w, workflows.RunLimits{PerHour: 2, AtOnce: 1})
	first, queued, second := insert(one, "member:a"), insert(one, "member:b"), insert(two, "member:c")
	if first.State != workflows.RunRunning || queued.State != workflows.RunQueued || second.State != workflows.RunRunning {
		t.Fatalf("states: %s %s %s", first.State, queued.State, second.State)
	}
	skipped := insert(one, "member:d")
	if skipped.State != workflows.RunSkipped {
		t.Errorf("past the hour's runs in one channel: %s", skipped.State)
	}
	enqueued()
	endRun(t, s, first, workflows.RunSucceeded, "")
	if got := enqueued(); !slices.Equal(got, []uuid.UUID{queued.ID}) {
		t.Errorf("enqueued after the end in its channel: %v", got)
	}
	inTwo, err := s.Runs(t.Context(), w.ID, two, uuid.UUID{}, 10)
	if err != nil || len(inTwo) != 1 || inTwo[0].ID != second.ID {
		t.Errorf("the runs in one channel: %+v %v", inTwo, err)
	}
}

// workspaceFailures: the failures in a row count in each channel alone.
func workspaceFailures(t *testing.T, s workflows.Store) {
	w := workspaceWorkflow(t, s, memberDef)
	one, two := uuid.NewV7(), uuid.NewV7()
	insert := inChannel(t, s, w, workflows.RunLimits{PerHour: 10, AtOnce: 10})
	endRun(t, s, insert(two, "member:a"), workflows.RunFailed, workflows.ErrorStepFailed)
	insert(one, "member:b")
	for channel, want := range map[uuid.UUID]int{two: 1, one: 0} {
		n, err := s.FailedInARow(t.Context(), w.ID, channel, 5)
		if err != nil || n != want {
			t.Errorf("failed in a row in %v: %d %v; want %d", channel, n, err, want)
		}
	}
}

// inChannel inserts runs of w within l, each in the channel given.
func inChannel(t *testing.T, s workflows.Store, w workflows.Workflow, l workflows.RunLimits) func(uuid.UUID, string) workflows.Run {
	return func(channelID uuid.UUID, key string) workflows.Run {
		t.Helper()
		r := newRun(w, key, runAt)
		r.ChannelID = channelID
		got, added, err := s.InsertRun(t.Context(), r, l)
		if err != nil || !added {
			t.Fatalf("insert %s: %v %v", key, added, err)
		}
		return got
	}
}

// endRun ends r in state, failed with code.
func endRun(t *testing.T, s workflows.Store, r workflows.Run, state workflows.RunState, code string) {
	t.Helper()
	ended := r
	ended.State, ended.Error, ended.EndedAt, ended.Position = state, code, runAt.Add(time.Minute), ""
	if err := s.MoveRun(t.Context(), ended, r, nil, workflows.RunEventOf(ended)); err != nil {
		t.Fatal(err)
	}
}

// workspaceSchedule: a due workspace schedule, which has no owner, fires,
// and each run fire gives is inserted within its own channel's limits,
// each with its own job.
func workspaceSchedule(t *testing.T, s workflows.Store, enqueued func() []uuid.UUID) {
	w := workspaceWorkflow(t, s, `{"trigger":{"kind":"schedule","everyMinutes":5},"steps":[{"id":"a","kind":"wait","minutes":1}]}`)
	channels := []uuid.UUID{uuid.NewV7(), uuid.NewV7()}
	// keyed makes each run's trigger key its channel's, as runs.fire does.
	fire := func(keyed bool) workflows.Fire {
		return func(got workflows.Workflow, due time.Time, _ bool) (time.Time, []workflows.Start, error) {
			if got.ID != w.ID || got.LabelID != w.LabelID {
				t.Errorf("fired %+v", got)
			}
			var starts []workflows.Start
			for _, c := range channels {
				r := newRun(w, "schedule:"+due.Format(time.RFC3339), runAt)
				r.ChannelID, r.Trigger = c, "schedule"
				if keyed {
					r.TriggerKey += ":" + c.String()
				}
				starts = append(starts, workflows.Start{Run: r, Limits: workflows.RunLimits{PerHour: 10, AtOnce: 10}})
			}
			return runAt.Add(5 * time.Minute), starts, nil
		}
	}
	enqueued()
	claimed, started, err := s.DueSchedule(t.Context(), runAt, nil, fire(false))
	if err != nil || claimed != w.ID {
		t.Fatalf("claimed %v %v", claimed, err)
	}
	// The trigger key is the workflow's per event: the second channel's
	// run of the same time is the first one's. So the store keeps a key
	// per workflow, and the engine makes it per channel.
	if len(started) != 1 || len(enqueued()) != 1 {
		t.Errorf("one key, one run: %+v", started)
	}
	claimed, started, err = s.DueSchedule(t.Context(), runAt.Add(5*time.Minute), nil, fire(true))
	if err != nil || claimed != w.ID || len(started) != 2 || len(enqueued()) != 2 {
		t.Errorf("the next time, a key per channel: %v %+v %v", claimed, started, err)
	}
}

// workspacePauses: a pause in one channel shows there alone, once.
func workspacePauses(t *testing.T, s workflows.Store) {
	w := workspaceWorkflow(t, s, memberDef)
	other := workspaceWorkflow(t, s, memberDef)
	here := uuid.NewV7()
	pause := func(workflowID uuid.UUID, reason string) bool {
		t.Helper()
		paused, err := s.PauseIn(t.Context(), workflowID, here, reason, runAt, workflows.Event{ChannelID: here, WorkflowID: workflowID})
		if err != nil {
			t.Fatal(err)
		}
		return paused
	}
	if !pause(w.ID, workflows.ErrorAgentLimit) || pause(w.ID, workflows.PauseFailures) || pause(uuid.NewV7(), workflows.PauseFailures) {
		t.Error("paused once, only a workflow that is there")
	}
	inHere, err := s.Labeled(t.Context(), []uuid.UUID{w.LabelID, other.LabelID}, here)
	if err != nil || len(inHere) != 2 {
		t.Fatalf("as they stand here: %+v %v", inHere, err)
	}
	if got := inHere[0]; got.ID != w.ID || got.Enabled || got.PausedReason != workflows.ErrorAgentLimit || got.LabelID != w.LabelID {
		t.Errorf("paused here: %+v", got)
	}
	if !inHere[1].Enabled {
		t.Errorf("another workflow here: %+v", inHere[1])
	}
	pausedIn(t, s, w, other)
}

// pausedIn: the channels each workspace workflow paused in are listed,
// the oldest pause first, with its reason; one paused in none is left out.
func pausedIn(t *testing.T, s workflows.Store, w, other workflows.Workflow) {
	t.Helper()
	there := uuid.NewV7()
	if _, err := s.PauseIn(t.Context(), w.ID, there, workflows.PauseFailures, runAt.Add(time.Minute), workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	pauses, err := s.Pauses(t.Context(), []uuid.UUID{w.ID, other.ID})
	if err != nil || len(pauses) != 1 || len(pauses[w.ID]) != 2 {
		t.Fatalf("pauses: %v %v", pauses, err)
	}
	got := pauses[w.ID][1]
	if got.ChannelID != there || got.Reason != workflows.PauseFailures || !got.PausedAt.Equal(runAt.Add(time.Minute)) {
		t.Errorf("the later pause: %+v", got)
	}
}

// workspaceResumeIn: resuming in one channel ends the pause there alone,
// with its event, once; its failed runs there count from then.
func workspaceResumeIn(t *testing.T, s workflows.Store) {
	w := workspaceWorkflow(t, s, memberDef)
	here, there := uuid.NewV7(), uuid.NewV7()
	insert := inChannel(t, s, w, workflows.RunLimits{PerHour: 10, AtOnce: 10})
	endRun(t, s, insert(here, "member:a"), workflows.RunFailed, workflows.ErrorStepFailed)
	before, err := s.FailedInARow(t.Context(), w.ID, here, 5)
	if err != nil || before != 1 {
		t.Fatalf("failures here before: %d %v", before, err)
	}
	for _, c := range []uuid.UUID{here, there} {
		if _, err := s.PauseIn(t.Context(), w.ID, c, workflows.PauseFailures, runAt, workflows.Event{}); err != nil {
			t.Fatal(err)
		}
	}
	ev := workflows.Event{ChannelID: here, WorkflowID: w.ID}
	resumed, err := s.ResumeIn(t.Context(), w.ID, here, runAt.Add(time.Hour), ev)
	if err != nil || !resumed {
		t.Fatalf("resumed: %v %v", resumed, err)
	}
	again, err := s.ResumeIn(t.Context(), w.ID, here, runAt.Add(time.Hour), ev)
	if err != nil || again {
		t.Errorf("resumed twice: %v %v", again, err)
	}
	pausedHere, _ := s.PausedIn(t.Context(), w.ID, here)
	pausedThere, _ := s.PausedIn(t.Context(), w.ID, there)
	if pausedHere || !pausedThere {
		t.Errorf("paused here %v, there %v", pausedHere, pausedThere)
	}
	failed, err := s.FailedInARow(t.Context(), w.ID, here, 5)
	if err != nil || failed != 0 {
		t.Errorf("failures here count from the resume: %d %v", failed, err)
	}
}

// workspaceLatePause: a pause for a cause from before a resume in the
// channel, or at its time, comes too late, as the admin resumed after it;
// one from after the resume holds.
func workspaceLatePause(t *testing.T, s workflows.Store) {
	w := workspaceWorkflow(t, s, memberDef)
	here := uuid.NewV7()
	if _, err := s.PauseIn(t.Context(), w.ID, here, workflows.PauseFailures, runAt, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResumeIn(t.Context(), w.ID, here, runAt.Add(time.Hour), workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	late, err := s.PauseIn(t.Context(), w.ID, here, workflows.PauseFailures, runAt.Add(time.Hour), workflows.Event{})
	if err != nil || late {
		t.Errorf("a pause from before the resume: %v %v", late, err)
	}
	later, err := s.PauseIn(t.Context(), w.ID, here, workflows.PauseFailures, runAt.Add(2*time.Hour), workflows.Event{})
	if err != nil || !later {
		t.Errorf("a pause from after the resume: %v %v", later, err)
	}
}

// workspacePlaces: the workspace workflows whose account joined a channel
// are found by the channel, until the account leaves it.
func workspacePlaces(t *testing.T, s workflows.Store) {
	w, other := workspaceWorkflow(t, s, memberDef), workspaceWorkflow(t, s, memberDef)
	here, there := uuid.NewV7(), uuid.NewV7()
	for _, j := range []struct{ w, c uuid.UUID }{{w.ID, here}, {w.ID, there}, {other.ID, there}} {
		account := w.AccountID
		if j.w == other.ID {
			account = other.AccountID
		}
		if err := s.JoinPlace(t.Context(), j.w, account, j.c); err != nil {
			t.Fatal(err)
		}
	}
	joined, err := s.JoinedIn(t.Context(), here)
	if err != nil || len(joined) != 1 || joined[0].ID != w.ID || joined[0].LabelID != w.LabelID {
		t.Errorf("joined here: %+v %v", joined, err)
	}
	if err := s.LeavePlace(t.Context(), w.AccountID, here); err != nil {
		t.Fatal(err)
	}
	if joined, err := s.JoinedIn(t.Context(), here); err != nil || len(joined) != 0 {
		t.Errorf("joined here after leaving: %+v %v", joined, err)
	}
	if joined, err := s.JoinedIn(t.Context(), there); err != nil || len(joined) != 2 {
		t.Errorf("joined there: %+v %v", joined, err)
	}
	workspaceOpenRuns(t, s, w, here, there)
}

// workspaceOpenRuns: a workflow's open runs count in each channel alone,
// queued and waiting ones too.
func workspaceOpenRuns(t *testing.T, s workflows.Store, w workflows.Workflow, here, there uuid.UUID) {
	t.Helper()
	insert := inChannel(t, s, w, workflows.RunLimits{PerHour: 10, AtOnce: 1})
	first, queued := insert(here, "member:a"), insert(here, "member:b")
	insert(there, "member:c")
	if queued.State != workflows.RunQueued {
		t.Fatalf("not queued: %s", queued.State)
	}
	open, err := s.OpenRunsIn(t.Context(), w.ID, here)
	if err != nil || open != 2 {
		t.Errorf("open here: %d %v", open, err)
	}
	endRun(t, s, first, workflows.RunSucceeded, "")
	open, err = s.OpenRunsIn(t.Context(), w.ID, here)
	if err != nil || open != 1 {
		t.Errorf("open here after one ended: %d %v", open, err)
	}
}

// workspaceResume: resuming ends the pause in every channel; the stored
// workflow has no channel and no owner, and its versions say who wrote
// them.
func workspaceResume(t *testing.T, s workflows.Store) {
	w := workspaceWorkflow(t, s, memberDef)
	here, there := uuid.NewV7(), uuid.NewV7()
	_, err := s.PauseIn(t.Context(), w.ID, here, workflows.PauseFailures, runAt, workflows.Event{})
	if err != nil {
		t.Fatal(err)
	}
	pausedThere, err := s.PausedIn(t.Context(), w.ID, there)
	if err != nil || pausedThere {
		t.Errorf("paused there: %v %v", pausedThere, err)
	}
	if err := s.Resume(t.Context(), w.ID, runAt.Add(time.Minute), workflows.Event{WorkflowID: w.ID}); err != nil {
		t.Fatal(err)
	}
	pausedHere, err := s.PausedIn(t.Context(), w.ID, here)
	if err != nil || pausedHere {
		t.Errorf("after resuming: %v %v", pausedHere, err)
	}
	stored, err := s.Workflow(t.Context(), w.ID)
	if err != nil || stored.ChannelID != (uuid.UUID{}) || stored.OwnerID != (uuid.UUID{}) || stored.AccountID != w.AccountID {
		t.Errorf("stored: %+v %v", stored, err)
	}
	vs, err := s.Versions(t.Context(), w.ID, 0, 1)
	if err != nil || len(vs) != 1 || vs[0].CreatedBy != w.WrittenBy {
		t.Errorf("written by: %+v %v", vs, err)
	}
}

// busiest: a workflow's runs of the last hour and its open ones count in
// each channel apart; a skipped run is no run of the hour, and an older
// run still open counts only as open.
func busiest(t *testing.T, s workflows.Store) {
	w := workspaceWorkflow(t, s, memberDef)
	one, two := uuid.NewV7(), uuid.NewV7()
	l := workflows.RunLimits{PerHour: 2, AtOnce: 5}
	old := newRun(w, "member:old", runAt.Add(-2*time.Hour))
	old.ChannelID = one
	if _, _, err := s.InsertRun(t.Context(), old, l); err != nil {
		t.Fatal(err)
	}
	insert := inChannel(t, s, w, l)
	insert(one, "member:a")
	insert(one, "member:b")
	skipped := insert(one, "member:c")
	if skipped.State != workflows.RunSkipped {
		t.Fatalf("past the hour's runs: %s", skipped.State)
	}
	insert(two, "member:d")
	all, err := s.BusiestWorkflows(t.Context(), runAt.Add(-time.Hour), 100)
	if err != nil {
		t.Fatal(err)
	}
	got := slices.DeleteFunc(all, func(u workflows.RunUse) bool { return u.WorkflowID != w.ID })
	want := []workflows.RunUse{
		{WorkflowID: w.ID, ChannelID: one, Name: w.Name, LastHour: 2, Open: 3},
		{WorkflowID: w.ID, ChannelID: two, Name: w.Name, LastHour: 1, Open: 1},
	}
	if !slices.Equal(got, want) {
		t.Errorf("busiest = %+v, want %+v", got, want)
	}
}

// workspaceResumedIn: when a workspace workflow was resumed in one
// channel; zero where it never was.
func workspaceResumedIn(t *testing.T, s workflows.Store) {
	w := workspaceWorkflow(t, s, memberDef)
	here := uuid.NewV7()
	never, err := s.ResumedIn(t.Context(), w.ID, here)
	if err != nil || !never.IsZero() {
		t.Errorf("before a resume: %v %v", never, err)
	}
	_, err = s.PauseIn(t.Context(), w.ID, here, workflows.PauseFailures, runAt, workflows.Event{})
	if err != nil {
		t.Fatal(err)
	}
	at := runAt.Add(time.Hour)
	_, err = s.ResumeIn(t.Context(), w.ID, here, at, workflows.Event{WorkflowID: w.ID})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.ResumedIn(t.Context(), w.ID, here)
	if err != nil || !got.Equal(at) {
		t.Errorf("resumed at %v, want %v: %v", got, at, err)
	}
}
