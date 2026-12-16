// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
)

const waitHour = `{"trigger":{"kind":"command","command":"x"},"steps":[{"id":"later","kind":"wait","minutes":60},{"id":"say","kind":"post","text":"done"}]}`

// atOnce is a world whose workflows run one at a time.
func atOnce(t *testing.T) *world {
	t.Helper()
	w := newWorld(t)
	w.runs = runs.NewService(runs.Ports{
		Store: w.store, Definitions: w.defs, Chat: w.chat, Accounts: w.accounts, Audit: w.audit,
		Now: func() time.Time { return w.now },
	})
	one := workflows.DefaultPolicy()
	one.Limits.RunsAtOnce = 1
	if err := w.store.SetPolicy(context.Background(), one, 0); err != nil {
		t.Fatal(err)
	}
	return w
}

// The round ends every run past its deadline, queued, running and
// waiting alike, and gives a running run whose job is gone (River gave
// up on it) a new one.
func TestTheRoundEndsOverdueRunsAndRequeuesLostJobs(t *testing.T) {
	w := atOnce(t)
	wf := w.create(waitHour)
	waiting, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	queued, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil || queued.State != workflows.RunQueued {
		t.Fatalf("the second run: %+v %v", queued, err)
	}
	other := w.create(commandPost)
	lost, err := w.runs.Start(w.as(w.member), other.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	// The running run's job is gone: nothing works it.
	if got := w.store.Enqueued(); !slices.Contains(got, lost.ID) {
		t.Fatalf("enqueued %v", got)
	}
	w.now = w.now.Add(20 * time.Minute)
	if err := w.runs.Round(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := w.store.Enqueued(); !slices.Equal(got, []uuid.UUID{lost.ID}) {
		t.Errorf("after the round: enqueued %v; want the run that lost its job", got)
	}
	w.store.Enqueued()
	w.now = w.now.Add(workflows.RunTimeout)
	if err := w.runs.Round(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{waiting.ID, queued.ID, lost.ID} {
		if d := w.run(id); d.State != workflows.RunFailed || d.Error != workflows.ErrorTimedOut {
			t.Errorf("run %v past its deadline: %s %s", id, d.State, d.Error)
		}
	}
}

// Only a running or waiting run that ends gives its place among the runs
// at once to a queued one; a canceled queued run gives none. A retry
// counts the open runs as a start does.
func TestTheRunsAtOnceHoldThroughCancelAndRetry(t *testing.T) {
	w := atOnce(t)
	wf := w.create(waitHour)
	first, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	second, _ := w.runs.Start(w.as(w.member), wf.ID, "")
	w.now = w.now.Add(time.Second)
	third, _ := w.runs.Start(w.as(w.member), wf.ID, "")
	if second.State != workflows.RunQueued || third.State != workflows.RunQueued {
		t.Fatalf("queued: %s %s", second.State, third.State)
	}
	if _, err := w.runs.Cancel(w.as(w.owner), second.ID); err != nil {
		t.Fatal(err)
	}
	if d := w.run(third.ID); d.State != workflows.RunQueued {
		t.Errorf("a canceled queued run started another: %s", d.State)
	}
	if _, err := w.runs.Cancel(w.as(w.owner), first.ID); err != nil {
		t.Fatal(err)
	}
	if d := w.run(third.ID); d.State != workflows.RunRunning {
		t.Errorf("a waiting run ended, the queued one: %s", d.State)
	}

	// A run that waits, then fails; a retry while another run waits finds
	// the one place taken and queues.
	w2 := atOnce(t)
	wf2 := w2.create(fmt.Sprintf(`{"trigger":{"kind":"command","command":"x"},"steps":[{"id":"later","kind":"wait","minutes":60},
	  {"id":"say","kind":"ask","people":["%s"],"question":"x","actions":["Yes"]}]}`, w2.other))
	failed, err := w2.runs.Start(w2.as(w2.member), wf2.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w2.work()
	w2.now = w2.now.Add(time.Hour)
	if err := w2.runs.Round(context.Background()); err != nil {
		t.Fatal(err)
	}
	w2.work()
	if d := w2.run(failed.ID); d.State != workflows.RunFailed {
		t.Fatalf("the first run: %s", d.State)
	}
	if _, err := w2.runs.Start(w2.as(w2.member), wf2.ID, ""); err != nil {
		t.Fatal(err)
	}
	w2.work()
	again, err := w2.runs.Retry(w2.as(w2.owner), failed.ID)
	if err != nil || again.State != workflows.RunQueued {
		t.Errorf("a retry while the runs at once are full: %+v %v", again.State, err)
	}
}

// A new owner ends the open runs of the versions before, which they did
// not approve; such a run is not retried, and a run is read with a key
// limited to channels only if its own version stays within them.
func TestANewOwnerEndsTheRunsOfOlderVersions(t *testing.T) {
	w := newWorld(t)
	wf := w.create(`{"trigger":{"kind":"command","command":"x"},"steps":[{"id":"later","kind":"wait","minutes":60},
	  {"id":"say","kind":"post","place":"` + w.second.String() + `","text":"x"}]}`)
	old, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	w.chat.members[w.channel][w.member] = chat.RoleOwner
	w.now = w.now.Add(time.Minute)
	changed, err := w.defs.Update(w.as(w.member), wf.ID, workflows.Change{Version: wf.Version, Definition: []byte(waitHour)})
	if err != nil || changed.OwnerID != w.member {
		t.Fatalf("taken over: %+v %v", changed, err)
	}
	d := w.run(old.ID)
	if d.State != workflows.RunFailed || d.Error != workflows.ErrorOwnerChanged {
		t.Fatalf("the old version's run: %s %s", d.State, d.Error)
	}
	if _, err := w.runs.Retry(w.as(w.member), old.ID); !errors.Is(err, workflows.ErrConflict) {
		t.Errorf("a retry of the old version: %v", err)
	}
	limited := identity.WithPrincipal(context.Background(), identity.Principal{
		UserID: w.member, Role: identity.RoleMember, KeyID: uuid.NewV7(), Channels: []uuid.UUID{w.channel},
	})
	if _, err := w.runs.Get(limited, old.ID); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("a run whose version acted beyond the key's channels: %v", err)
	}
	current, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.runs.Get(limited, current.ID); err != nil {
		t.Errorf("a run of the current version within them: %v", err)
	}
	listed, next, err := w.runs.List(limited, wf.ID, uuid.UUID{}, 2)
	if err != nil || len(listed) != 1 || listed[0].ID != current.ID || next != old.ID {
		t.Errorf("the key's list: %d runs, next %v, %v; want only the current version's, and on after the old one", len(listed), next, err)
	}
}

// Who starts a command's run sees it as a replay of the request would
// show it: the data only when they manage the workflow.
func TestAStartShowsTheDataOnlyToAManager(t *testing.T) {
	w := newWorld(t)
	wf := w.create(commandPost)
	started, err := w.runs.Start(w.as(w.member), wf.ID, "secret")
	if err != nil || started.Data != nil {
		t.Errorf("a member's start: %+v %v", started.Data, err)
	}
	started, err = w.runs.Start(w.as(w.owner), wf.ID, "mine")
	if err != nil || started.Data["trigger.text"] != "mine" {
		t.Errorf("a manager's start: %+v %v", started.Data, err)
	}
}
