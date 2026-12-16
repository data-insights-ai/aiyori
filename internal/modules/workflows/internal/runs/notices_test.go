// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"fmt"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// The owner hears of failed runs once per cause and day, and once of the
// pause that FailuresBeforePause of them in a row cause; a failure the
// next day is news again.
func TestTheOwnerHearsOfFailedRunsAndThePauseOncePerDay(t *testing.T) {
	w := newWorld(t)
	wf := w.create(fmt.Sprintf(failingStep, w.other))
	for range workflows.DefaultLimits.FailuresBeforePause {
		w.runOnce(wf.ID)
	}
	failed, paused := w.noticesFrom(workflows.SourceWorkflowRunFailed), w.noticesFrom(workflows.SourceWorkflowPaused)
	if len(failed) != 1 || len(paused) != 1 {
		t.Fatalf("%d failed and %d paused notices; want one each", len(failed), len(paused))
	}
	w.checkNotice(failed[0], wf, workflows.SourceWorkflowRunFailed)
	w.checkNotice(paused[0], wf, workflows.SourceWorkflowPaused)
	if paused[0].Line["en"] != "A workflow paused in {place} after too many failed runs in a row" {
		t.Errorf("the pause's text: %q", paused[0].Line["en"])
	}
	if err := w.setEnabled(wf.ID, true); err != nil {
		t.Fatal(err)
	}
	w.now = w.now.Add(24 * time.Hour)
	w.runOnce(wf.ID)
	if n := len(w.noticesFrom(workflows.SourceWorkflowRunFailed)); n != 2 {
		t.Errorf("%d failed-run notices after a failure the next day; want 2", n)
	}
}

// A workflow paused because its account was disabled tells its owner why.
func TestTheOwnerHearsWhyTheWorkflowPaused(t *testing.T) {
	w := newWorld(t)
	wf := w.create(commandPost)
	account := w.postOnce(wf.ID)
	w.accounts.disable(account)
	w.now = w.now.Add(time.Second)
	w.runOnce(wf.ID)
	paused := w.noticesFrom(workflows.SourceWorkflowPaused)
	if len(paused) != 1 || paused[0].Line["en"] != "A workflow paused in {place}: an admin disabled its account" {
		t.Fatalf("pause notices %+v", paused)
	}
	w.checkNotice(paused[0], wf, workflows.SourceWorkflowPaused)
}

// runOnce starts a command run and works it to its end.
func (w *world) runOnce(workflowID uuid.UUID) {
	w.t.Helper()
	if _, err := w.runs.Start(w.as(w.member), workflowID, ""); err != nil {
		w.t.Fatal(err)
	}
	w.now = w.now.Add(time.Second)
	w.work()
}

// checkNotice checks that n tells wf's owner of wf from source, in its
// channel, in every language.
func (w *world) checkNotice(n notify.Request, wf workflows.Workflow, source notify.Source) {
	w.t.Helper()
	if len(n.Recipients) != 1 || n.Recipients[0].UserID != w.owner || n.Recipients[0].Source != source {
		w.t.Errorf("recipients %+v; want the owner from %s", n.Recipients, source)
	}
	if n.ChannelID != wf.ChannelID || n.Subject.Kind != workflows.SubjectWorkflow || n.Subject.ID != wf.ID {
		w.t.Errorf("notice %+v; want the workflow in its channel", n)
	}
	for _, lang := range []string{"en", "de", "es"} {
		if n.Line[lang] == "" {
			w.t.Errorf("no %s text: %+v", lang, n.Line)
		}
	}
}

// noticesFrom are the notices the store wrote from source.
func (w *world) noticesFrom(source notify.Source) []notify.Request {
	var out []notify.Request
	for _, n := range w.store.Notices() {
		if len(n.Recipients) > 0 && n.Recipients[0].Source == source {
			out = append(out, n)
		}
	}
	return out
}
