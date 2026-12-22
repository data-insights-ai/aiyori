// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

// brokenParts is a store that cannot give idle runs new jobs, nor read
// the workflow broken's limits, as a statement that times out.
type brokenParts struct {
	*workflowstest.Store
	broken uuid.UUID
}

func (brokenParts) RequeueIdle(context.Context, time.Time, int) (int, error) {
	return 0, errors.New("statement timeout")
}

func (s brokenParts) DueSchedule(ctx context.Context, now time.Time, skip []uuid.UUID, fire workflows.Fire) (uuid.UUID, []workflows.Run, error) {
	return s.Store.DueSchedule(ctx, now, skip, func(w workflows.Workflow, due time.Time, current bool) (time.Time, []workflows.Start, error) {
		if w.ID == s.broken {
			return time.Time{}, nil, errors.New("statement timeout")
		}
		return fire(w, due, current)
	})
}

// What one part of the round or one schedule meets never stops the
// others: the round reports it and every other schedule fires.
func TestABrokenPartOfTheRoundStopsNoSchedule(t *testing.T) {
	w := newWorld(t)
	daily := `{"trigger":{"kind":"schedule","times":["10:00"],"timeZone":"UTC"},"steps":[{"id":"p","kind":"post","text":"daily"}]}`
	first, _, last := w.create(daily), w.create(daily), w.create(daily)
	if err := w.runs.Round(t.Context()); err != nil {
		t.Fatal(err)
	}
	w.now = w.now.Add(time.Hour)
	for _, broken := range []uuid.UUID{first.ID, last.ID} {
		w.onStore(brokenParts{Store: w.store, broken: broken})
		if err := w.runs.Round(t.Context()); err == nil {
			t.Error("the round said nothing")
		}
	}
	w.work()
	if n := len(w.chat.posted()); n != 3 {
		t.Errorf("%d schedules fired; want each once, whichever failed", n)
	}
}
