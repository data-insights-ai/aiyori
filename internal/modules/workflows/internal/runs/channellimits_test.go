// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"fmt"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
)

// channelLimits stores the channel's own limits as change leaves them, as
// its owner, from the version stored.
func (w *world) channelLimits(change func(*workflows.ChannelLimits)) {
	w.t.Helper()
	read, err := w.defs.ChannelLimits(w.as(w.owner), w.channel)
	if err != nil {
		w.t.Fatal(err)
	}
	l := read.ChannelLimits
	change(&l)
	_, err = w.defs.SetChannelLimits(w.as(w.owner), l)
	if err != nil {
		w.t.Fatal(err)
	}
}

// A run past the channel's own runs per hour is skipped, though the
// workspace's allows more.
func TestTheChannelsRunsPerHourHold(t *testing.T) {
	w := newWorld(t)
	w.channelLimits(func(l *workflows.ChannelLimits) { l.Values.RunsPerHour = new(1) })
	wf := w.create(commandPost)
	_, err := w.runs.Start(w.as(w.member), wf.ID, "first")
	if err != nil {
		t.Fatal(err)
	}
	second, err := w.runs.Start(w.as(w.member), wf.ID, "second")
	if err != nil || second.State != workflows.RunSkipped || second.Error != workflows.ErrorPerHour {
		t.Errorf("the second run %s %s, %v; want skipped as perHour", second.State, second.Error, err)
	}
}

// A run past the channel's own runs at once queues, and so does a
// schedule's.
func TestTheChannelsRunsAtOnceHold(t *testing.T) {
	w := newWorld(t)
	w.channelLimits(func(l *workflows.ChannelLimits) { l.Values.RunsAtOnce = new(1) })
	wf := w.create(waitHour)
	_, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	queued, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil || queued.State != workflows.RunQueued {
		t.Errorf("the second run %s, %v; want queued", queued.State, err)
	}
	scheduled := w.create(`{"trigger":{"kind":"schedule","everyMinutes":15},"steps":[{"id":"later","kind":"wait","minutes":60}]}`)
	for _, after := range []time.Duration{0, 15 * time.Minute, 15 * time.Minute} {
		w.now = w.now.Add(after)
		err := w.runs.Round(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		w.work()
	}
	list, _, err := w.runs.List(w.as(w.owner), scheduled.ID, uuid.UUID{}, 10)
	if err != nil || len(list) != 2 || list[0].State != workflows.RunQueued {
		t.Errorf("the schedule's runs %+v, %v; want the second queued", list, err)
	}
}

// The channel's own failed runs in a row pause its workflow.
func TestTheChannelsFailuresPauseTheWorkflow(t *testing.T) {
	w := newWorld(t)
	w.channelLimits(func(l *workflows.ChannelLimits) { l.Values.FailuresBeforePause = new(1) })
	wf := w.create(fmt.Sprintf(failingStep, w.other))
	_, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	got, err := w.defs.Get(w.as(w.owner), wf.ID)
	if err != nil || got.Enabled {
		t.Errorf("after one failed run: %+v %v; want it paused", got, err)
	}
}

// A workspace value lowered below the channel's holds for the channel at
// once: its next run is counted with the workspace's.
func TestAWorkspaceValueLoweredBelowTheChannelsHoldsAtOnce(t *testing.T) {
	w := newWorld(t)
	w.channelLimits(func(l *workflows.ChannelLimits) { l.Values.RunsPerHour = new(100) })
	w.policy(func(p *workflows.Policy) { p.Limits.RunsPerHour = 1 })
	wf := w.create(commandPost)
	_, err := w.runs.Start(w.as(w.member), wf.ID, "first")
	if err != nil {
		t.Fatal(err)
	}
	second, err := w.runs.Start(w.as(w.member), wf.ID, "second")
	if err != nil || second.State != workflows.RunSkipped {
		t.Errorf("the second run %s, %v; want skipped", second.State, err)
	}
}

// The sweep empties a run's data after the shortest of the channel's
// retention, the policy's period and the channel owners' period for
// workflows, whichever of the three it is.
func TestTheSweepTakesTheShortestOfThreePeriods(t *testing.T) {
	for _, c := range []struct {
		name                    string
		channel, policy, owners int
	}{
		{"the channel's retention", 1, 5, 4},
		// The owners' period is held within the policy's; 0 sets none.
		{"the policy's period", 5, 1, 0},
		{"the channel owners' period", 5, 4, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			w.runs = runs.NewService(runs.Ports{
				Store: w.store, Definitions: w.defs, Chat: w.chat, Accounts: w.accounts, Audit: w.audit,
				Now:  func() time.Time { return w.now },
				Held: func(context.Context) (records.HeldScope, error) { return records.HeldScope{}, nil },
			})
			w.policy(func(p *workflows.Policy) { p.RetentionDays = c.policy })
			w.channelLimits(func(l *workflows.ChannelLimits) { l.RetentionDays = c.owners })
			wf := w.create(commandPost)
			started, err := w.runs.Start(w.as(w.member), wf.ID, "deploy now")
			if err != nil {
				t.Fatal(err)
			}
			w.work()
			sweep := func(at time.Duration) module.Retention {
				now := w.now.Add(at)
				return module.Retention{Now: now, Expiries: []records.Expiry{{Channel: w.channel, Before: now.AddDate(0, 0, -c.channel)}}}
			}
			removed, err := w.runs.Retain(context.Background(), sweep(12*time.Hour))
			if err != nil || removed["workflowRunData"] != 0 {
				t.Fatalf("within a day: removed %v, %v", removed, err)
			}
			removed, err = w.runs.Retain(context.Background(), sweep(36*time.Hour))
			if err != nil || removed["workflowRunData"] != 1 || len(w.run(started.ID).Data) != 0 {
				t.Errorf("after a day and a half: removed %v, %v", removed, err)
			}
		})
	}
}
