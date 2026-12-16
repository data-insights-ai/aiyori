// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows_test

import (
	"strconv"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/notify/notifytest"
)

// An owner who can no longer reach the workflow's channel still hears
// that it paused and that its run failed: those notices are of no
// conversation, since notify tells a person of a conversation only while
// they may read it. A notice of another cause in that channel would not
// reach them, which the second delivery shows.
func TestAnOwnerWhoLostTheChannelHearsOfThePauseAndTheFailure(t *testing.T) {
	h := notifytest.NewHarness(t)
	owner, ownerID := h.Person()
	_, otherID := h.Person()
	w := workflows.Workflow{ID: uuid.NewV7(), ChannelID: h.Channel(otherID), OwnerID: ownerID, Name: "Stand-up"}
	at := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	for _, n := range append(workflows.PausedNotice(w, workflows.ErrorOwnerLost, at), workflows.RunFailedNotice(w, workflows.ErrorOwnerLost, at)...) {
		if n.ChannelID != (uuid.UUID{}) || strings.Contains(n.Line["en"], "{place}") || strings.Contains(n.Line["en"], w.Name) {
			t.Errorf("notice %+v; want one of no conversation that names neither place nor workflow", n)
		}
		h.Deliver(n)
	}
	if l := h.List(owner); len(l.Items) != 2 {
		t.Fatalf("the owner has %d notifications; want the pause and the failure", len(l.Items))
	}
	h.Deliver(workflows.PausedNotice(w, workflows.ErrorPlaceLost, at)[0])
	if l := h.List(owner); len(l.Items) != 2 {
		t.Errorf("a notice in a channel the owner cannot read reached them: %d", len(l.Items))
	}
}

// The pause's text counts the failures that cause it.
func TestThePausesTextCountsTheFailures(t *testing.T) {
	w := workflows.Workflow{ID: uuid.NewV7(), ChannelID: uuid.NewV7(), OwnerID: uuid.NewV7()}
	n := workflows.PausedNotice(w, workflows.PauseFailures, time.Now())
	if want := "after " + strconv.Itoa(workflows.FailuresBeforePause) + " failed runs"; !strings.Contains(n[0].Line["en"], want) {
		t.Errorf("text %q", n[0].Line["en"])
	}
}
