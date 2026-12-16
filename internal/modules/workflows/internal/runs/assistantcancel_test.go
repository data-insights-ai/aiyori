// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// waitingElsewhere starts a workflow whose assistant step asks in the
// second channel and waits for its answer, and returns the workflow, the
// run and the answer's id.
func (w *world) waitingElsewhere() (workflows.Workflow, uuid.UUID, uuid.UUID) {
	w.t.Helper()
	w.chat.join(w.second, w.bot)
	w.chat.kinds, w.chat.modes = map[uuid.UUID]chat.Kind{}, map[uuid.UUID]chat.AssistantMode{}
	wf := w.assistantFlow(w.second.String(), "")
	started, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		w.t.Fatal(err)
	}
	w.work()
	woken := w.chat.woken()
	if d := w.run(started.ID); d.State != workflows.RunWaiting || len(woken) != 1 {
		w.t.Fatalf("run %s %s, wakes %+v; want it waiting on its answer", d.State, d.Error, woken)
	}
	return wf, started.ID, woken[0].ReplyID
}

// wakeStep runs the step again, as a wake does.
func (w *world) wakeStep(reply uuid.UUID) {
	w.t.Helper()
	if _, err := w.store.WakeStep(context.Background(), reply, w.now); err != nil {
		w.t.Fatal(err)
	}
	w.work()
}

// round runs the round at the world's time and its jobs.
func (w *world) round() {
	w.t.Helper()
	if err := w.runs.Round(context.Background()); err != nil {
		w.t.Fatal(err)
	}
	w.work()
}

// checkCanceled checks that the run ended as want and its answer was
// canceled once, audited for the workflow's owner.
func (w *world) checkCanceled(run, reply uuid.UUID, state workflows.RunState, code string) {
	w.t.Helper()
	d := w.run(run)
	if d.State != state || d.Error != code {
		w.t.Errorf("run %s %s; want %s %s", d.State, d.Error, state, code)
	}
	if !slices.Equal(w.chat.canceled, []uuid.UUID{reply}) {
		w.t.Errorf("canceled %v; want the answer nothing waits for", w.chat.canceled)
	}
	if n := w.audit.count(audit.AssistantAnswerStopped); n != 1 {
		w.t.Errorf("%d stops audited; want one", n)
	}
	for _, st := range d.Steps {
		if st.State == workflows.StepRunning {
			w.t.Errorf("step %s still runs in an ended run", st.StepID)
		}
	}
}

// Whenever a run or its assistant step ends other than by its answer
// closing, the answer it asked for is canceled: nothing waits for it.
func TestAnAnswerNothingWaitsForIsCanceled(t *testing.T) {
	for name, c := range map[string]struct {
		end   func(w *world, wf workflows.Workflow, run, reply uuid.UUID)
		state workflows.RunState
		code  string
	}{
		"the owner lost the place": {func(w *world, _ workflows.Workflow, _, reply uuid.UUID) {
			w.chat.leave(w.second, w.owner)
			w.wakeStep(reply)
		}, workflows.RunFailed, workflows.ErrorPlaceLost},
		"the assistant may no longer answer there": {func(w *world, _ workflows.Workflow, _, reply uuid.UUID) {
			w.chat.modes[w.second] = chat.AssistantOff
			w.wakeStep(reply)
		}, workflows.RunFailed, workflows.ErrorAssistantLost},
		"a person canceled the run": {func(w *world, _ workflows.Workflow, run, _ uuid.UUID) {
			if _, err := w.runs.Cancel(w.as(w.owner), run); err != nil {
				w.t.Fatal(err)
			}
		}, workflows.RunCanceled, ""},
		"a person canceled the run while chat failed, and the round": {func(w *world, _ workflows.Workflow, run, _ uuid.UUID) {
			w.chat.cancelFails = errors.New("chat is down")
			if _, err := w.runs.Cancel(w.as(w.owner), run); err != nil {
				w.t.Fatal(err)
			}
			w.round()
		}, workflows.RunCanceled, ""},
		"a new owner": {func(w *world, wf workflows.Workflow, _, _ uuid.UUID) {
			w.chat.members[w.channel][w.member] = chat.RoleOwner
			if _, err := w.defs.Update(w.as(w.member), wf.ID, workflows.Change{Version: wf.Version, Definition: []byte(waitHour)}); err != nil {
				w.t.Fatal(err)
			}
			w.round()
		}, workflows.RunFailed, workflows.ErrorOwnerChanged},
		"the run timed out": {func(w *world, _ workflows.Workflow, _, _ uuid.UUID) {
			w.now = w.now.Add(31 * 24 * time.Hour)
			w.round()
		}, workflows.RunFailed, workflows.ErrorTimedOut},
		"the step timed out": {func(w *world, _ workflows.Workflow, _, _ uuid.UUID) {
			w.now = w.now.Add(time.Hour)
			w.round()
		}, workflows.RunFailed, workflows.ErrorStepFailed},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			wf, run, reply := w.waitingElsewhere()
			c.end(w, wf, run, reply)
			w.checkCanceled(run, reply, c.state, c.code)
		})
	}
}

// An answer that closed is the run's to read, and a sweep after it
// cancels nothing.
func TestAClosedAnswerIsNotCanceled(t *testing.T) {
	w := newWorld(t)
	_, run, reply := w.waitingElsewhere()
	w.chat.closeAnswer(reply, "done", "")
	if err := w.runs.AnswerChanged(context.Background(), reply); err != nil {
		t.Fatal(err)
	}
	w.work()
	w.round()
	if d := w.run(run); d.State != workflows.RunSucceeded || len(w.chat.canceled) != 0 {
		t.Errorf("run %s %s, canceled %v", d.State, d.Error, w.chat.canceled)
	}
}
