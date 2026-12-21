// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"fmt"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// A copy keeps its source's limits, which had no runs per hour, until
// a version of it is written: then the policy's hold.
func TestACopyKeepsItsSourcesRunsPerHourUntilItIsEdited(t *testing.T) {
	w := newWorld(t)
	w.channelLimits(func(l *workflows.ChannelLimits) { l.Values.RunsPerHour = new(1) })
	wf := w.create(commandPost)
	w.store.KeepCopyLimits(wf.ID)
	for _, text := range []string{"first", "second"} {
		r, err := w.runs.Start(w.as(w.member), wf.ID, text)
		if err != nil || r.State == workflows.RunSkipped {
			t.Fatalf("the copy's %s run %s, %v; want it to run", text, r.State, err)
		}
	}
	edited, err := w.defs.Update(w.as(w.owner), wf.ID, workflows.Change{Version: wf.Version, Definition: []byte(commandPost)})
	if err != nil || edited.CopyLimits {
		t.Fatalf("edit: %+v %v; want the policy's limits", edited, err)
	}
	r, err := w.runs.Start(w.as(w.member), wf.ID, "third")
	if err != nil || r.State != workflows.RunSkipped || r.Error != workflows.ErrorPerHour {
		t.Errorf("after the edit: %s %s, %v; want skipped as perHour", r.State, r.Error, err)
	}
}

// A copy's failed runs never pause it, as its source never paused for
// failures.
func TestACopyIsNotPausedByItsFailures(t *testing.T) {
	w := newWorld(t)
	w.channelLimits(func(l *workflows.ChannelLimits) { l.Values.FailuresBeforePause = new(1) })
	wf := w.create(fmt.Sprintf(failingStep, w.other))
	w.store.KeepCopyLimits(wf.ID)
	for range 2 {
		if _, err := w.runs.Start(w.as(w.member), wf.ID, ""); err != nil {
			t.Fatal(err)
		}
		w.work()
	}
	got, err := w.defs.Get(w.as(w.owner), wf.ID)
	if err != nil || !got.Enabled {
		t.Errorf("after failed runs: %+v %v; want it running", got, err)
	}
}

// A copy's data per run takes what its source took (256 KiB bodies), even
// under a policy that allows less.
func TestACopysDataPerRunTakesItsSourcesBodies(t *testing.T) {
	l := workflows.CopiedLimits(workflows.Limits{DataPerRun: 1 << 10, RunsPerHour: 1, RunsAtOnce: 1, FailuresBeforePause: 1})
	if l.DataPerRun < 512<<10 || l.FailuresBeforePause != 0 || l.RunsPerHour <= 1 || l.RunsAtOnce <= 1 {
		t.Errorf("copied limits %+v", l)
	}
}
