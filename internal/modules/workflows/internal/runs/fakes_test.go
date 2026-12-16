// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"errors"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

// Readable answers whether a person is a member of the channel.
func (c *fakeChat) Readable(_ context.Context, userID, channelID uuid.UUID) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, member := c.members[channelID][userID]; !member {
		return chat.ErrNotFound
	}
	return nil
}

// fakeReminders keeps the reminders the steps set, by id, with who set
// each: a second one of an id is the first.
type fakeReminders struct {
	mu  sync.Mutex
	set map[uuid.UUID]reminders.Reminder
}

func (f *fakeReminders) RemindFromWorkflow(ctx context.Context, person uuid.UUID, in reminders.NewReminder) (reminders.Reminder, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return reminders.Reminder{}, err
	}
	if r, ok := f.set[in.ID]; ok {
		return r, nil
	}
	if f.set == nil {
		f.set = map[uuid.UUID]reminders.Reminder{}
	}
	r := reminders.Reminder{ID: in.ID, UserID: person, Text: in.Text, RemindAt: in.RemindAt, SetBy: p.UserID}
	f.set[in.ID] = r
	return r, nil
}

func (f *fakeReminders) all() []reminders.Reminder {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]reminders.Reminder, 0, len(f.set))
	for _, r := range f.set {
		out = append(out, r)
	}
	return out
}

// onStore runs the world's workflows on store from now on.
func (w *world) onStore(store workflows.Store) {
	w.runs = runs.NewService(runs.Ports{
		Store: store, Definitions: w.defs, Chat: w.chat, Accounts: w.accounts, Audit: w.audit, Reminders: w.reminders,
		Now: func() time.Time { return w.now }, Limits: workflows.RunLimits{PerHour: 120, AtOnce: 10},
	})
}

// movesLost is a store whose next moves fail after the step acted, as a
// connection lost before the commit: River runs the job again.
type movesLost struct {
	*workflowstest.Store
	fails int
}

func (s *movesLost) MoveRun(ctx context.Context, next, from workflows.Run, steps []workflows.StepRun, ev workflows.RunEvent) error {
	if s.fails > 0 {
		s.fails--
		return errors.New("connection lost")
	}
	return s.Store.MoveRun(ctx, next, from, steps, ev)
}

// workAgain runs the enqueued jobs as work does, and each job that failed
// again a minute later, as River retries it.
func (w *world) workAgain() {
	w.t.Helper()
	for range 100 {
		ids := w.store.Enqueued()
		if len(ids) == 0 {
			return
		}
		for _, id := range ids {
			err := w.runs.Advance(context.Background(), id)
			for try := 0; err != nil; try++ {
				if try == 5 {
					w.t.Fatalf("advance %v: %v", id, err)
				}
				w.now = w.now.Add(time.Minute) // River retries after a backoff
				err = w.runs.Advance(context.Background(), id)
			}
		}
	}
	w.t.Fatal("jobs keep coming")
}
