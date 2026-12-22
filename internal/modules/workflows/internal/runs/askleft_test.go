// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// wokenBy has person answer the ask msg, unless zero, and works its run.
func (w *world) wokenBy(msg, person uuid.UUID) {
	w.t.Helper()
	if person != (uuid.UUID{}) && !w.chat.answer(msg, person, "a1", w.now) {
		w.t.Fatal("could not answer")
	}
	if err := w.runs.Answered(w.t.Context(), msg); err != nil {
		w.t.Fatal(err)
	}
	w.work()
}

// checkAskEnded checks how the run of the ask ended, that its buttons
// closed and that it waits for nobody any more.
func (w *world) checkAskEnded(run, msg uuid.UUID, state workflows.RunState) {
	w.t.Helper()
	if d := w.run(run); d.State != state {
		w.t.Errorf("run %s %s, want %s", d.State, d.Error, state)
	}
	if !w.chat.askOf(msg).closed {
		w.t.Error("the buttons stay open")
	}
	for _, person := range []uuid.UUID{w.owner, w.member} {
		left, err := w.store.AskedOf(w.t.Context(), person, uuid.UUID{}, time.Time{}, uuid.UUID{}, 10)
		if err != nil || len(left) != 0 {
			w.t.Errorf("still waits for %v: %+v %v", person, left, err)
		}
	}
}

// Somebody who left takes nobody else's answer with them: the first
// answer still counts, everyone's are those of who is left, and one given
// before its person left stays.
func TestAnAnswerCountsThoughAnotherLeft(t *testing.T) {
	t.Run("the first", func(t *testing.T) {
		w := newWorld(t)
		run, msg := w.startAsk(askThen(quoted(w.owner, w.member), ""))
		w.chat.leave(w.channel, w.member)
		w.wokenBy(msg, w.owner)
		w.checkAskEnded(run, msg, workflows.RunSucceeded)
	})
	t.Run("everyone's", func(t *testing.T) {
		w := newWorld(t)
		run, msg := w.startAsk(askThen(quoted(w.owner, w.member), `,"mode":"all"`))
		w.chat.leave(w.channel, w.member)
		w.wokenBy(msg, w.owner)
		w.checkAskEnded(run, msg, workflows.RunSucceeded)
	})
	t.Run("everyone's, one of them gone since", func(t *testing.T) {
		w := newWorld(t)
		run, msg := w.startAsk(askThen(quoted(w.owner, w.member), `,"mode":"all"`))
		w.wokenBy(msg, w.member)
		w.chat.leave(w.channel, w.member)
		w.wokenBy(msg, w.owner)
		w.checkAskEnded(run, msg, workflows.RunSucceeded)
	})
}

// An ask whose people are all gone fails, and closes its buttons.
func TestAnAskOfNobodyLeftFailsAndCloses(t *testing.T) {
	w := newWorld(t)
	run, msg := w.startAsk(askThen(quoted(w.member), ""))
	w.chat.leave(w.channel, w.member)
	w.wokenBy(msg, uuid.UUID{})
	w.checkAskEnded(run, msg, workflows.RunFailed)
}

// A question in a place its owner lost closes before the workflow's
// account leaves that place.
func TestAnAskInALostPlaceCloses(t *testing.T) {
	w := newWorld(t)
	w.chat.join(w.second, w.member)
	run, msg := w.startAsk(askThen(quoted(w.member), `,"place":"`+w.second.String()+`"`))
	account := w.chat.posted()[0].author
	w.chat.leave(w.second, w.owner)
	w.wokenBy(msg, uuid.UUID{})
	w.checkAskEnded(run, msg, workflows.RunFailed)
	if w.chat.isMember(w.second, account) {
		t.Error("the account stays in the place its owner lost")
	}
}
