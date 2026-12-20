// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package billing_test

import (
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// An admin reads the runs' limit per person with the people who started
// most runs in the last hour; an older run, a comparison's and a member
// do not count.
func TestAnAdminReadsTheRunsOfTheLastHour(t *testing.T) {
	w := newWorld(t, nil)
	for _, r := range []struct {
		person  uuid.UUID
		ago     time.Duration
		trigger runs.Trigger
	}{
		{w.adaID, time.Minute, runs.TriggerMention}, {w.adaID, 2 * time.Minute, runs.TriggerDirect},
		{w.bobID, time.Minute, runs.TriggerMention}, {w.bobID, 2 * time.Hour, runs.TriggerMention},
		{w.bobID, time.Minute, runs.TriggerEvaluation},
	} {
		run := runs.Run{ID: uuid.NewV7(), RequestedBy: r.person, ChannelID: w.general, Trigger: r.trigger, StartedAt: w.now.Add(-r.ago)}
		_, err := w.runs.StartRun(t.Context(), run, 1000)
		if err != nil {
			t.Fatal(err)
		}
	}
	got, err := w.service.RunUse(w.admin)
	want := []billing.Requested{{PersonID: w.adaID, Runs: 2}, {PersonID: w.bobID, Runs: 1}}
	if err != nil || got.PerPersonPerHour != 30 || !slices.Equal(got.People, want) {
		t.Fatalf("use %+v, %v", got, err)
	}
	_, err = w.service.RunUse(w.ada)
	if !errors.Is(err, assistant.ErrForbidden) {
		t.Errorf("a member: %v", err)
	}
}
