// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

// A post goes out as the workflow's account as identity authenticates it
// now: a disabled account posts nothing, fails the run and pauses the
// workflow.
func TestADisabledWorkflowAccountPostsNothing(t *testing.T) {
	w := newWorld(t)
	wf := w.create(commandPost)
	if _, err := w.runs.Start(w.as(w.member), wf.ID, ""); err != nil {
		t.Fatal(err)
	}
	w.work()
	posts := w.chat.posted()
	if len(posts) == 0 {
		t.Fatal("no post")
	}
	w.accounts.disable(posts[0].author)
	w.now = w.now.Add(1)
	started, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	if d := w.run(started.ID); d.State != workflows.RunFailed || d.Error != workflows.ErrorAccountLost {
		t.Errorf("a run of a disabled account: %s %s", d.State, d.Error)
	}
	if n := len(w.chat.posted()); n != len(posts) {
		t.Errorf("posted %d, want %d", n, len(posts))
	}
	if got, err := w.defs.Get(w.as(w.owner), wf.ID); err != nil || got.Enabled {
		t.Errorf("the workflow: %+v %v", got, err)
	}
}

// The account leaves a place its owner lost, as it leaves every place
// with its workflow.
func TestTheAccountLeavesAPlaceItsOwnerLost(t *testing.T) {
	w := newWorld(t)
	wf := w.create(`{"trigger":{"kind":"command","command":"x"},"steps":[
	  {"id":"elsewhere","kind":"post","place":"` + w.second.String() + `","text":"x"}]}`)
	if _, err := w.runs.Start(w.as(w.member), wf.ID, ""); err != nil {
		t.Fatal(err)
	}
	w.work()
	account := w.chat.posted()[0].author
	if !w.chat.isMember(w.second, account) {
		t.Fatal("the account did not join the place it posted in")
	}
	w.chat.leave(w.second, w.owner)
	w.now = w.now.Add(1)
	if _, err := w.runs.Start(w.as(w.member), wf.ID, ""); err != nil {
		t.Fatal(err)
	}
	w.work()
	if w.chat.isMember(w.second, account) {
		t.Error("the account stayed in a place its owner lost")
	}
	if places, err := w.store.AccountPlaces(context.Background(), account); err != nil || len(places) != 0 {
		t.Errorf("places kept: %v %v", places, err)
	}
}

// An account made for a workflow deleted meanwhile is disabled at once:
// the delete's job did not know it.
func TestAnAccountMadeWhileItsWorkflowWentIsDisabled(t *testing.T) {
	w := newWorld(t)
	wf := w.create(commandPost)
	if _, err := w.runs.Start(w.as(w.member), wf.ID, ""); err != nil {
		t.Fatal(err)
	}
	w.accounts.created = func() {
		if err := w.defs.Delete(w.as(w.owner), wf.ID); err != nil {
			t.Error(err)
		}
	}
	w.work()
	if len(w.accounts.made) != 1 || !w.accounts.isDisabled(w.accounts.made[0]) {
		t.Errorf("made %v; want it disabled", w.accounts.made)
	}
	if n := len(w.chat.posted()); n != 0 {
		t.Errorf("posted %d", n)
	}
}

// An account the step cannot disable is not left behind: the step fails
// with the error, so River retries it, and the account goes to the job
// that retires deleted workflows' accounts.
func TestAnAccountTheStepCannotDisableGoesToTheRetirement(t *testing.T) {
	w := newWorld(t)
	wf := w.create(commandPost)
	started, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	down := errors.New("identity is down")
	w.accounts.disableFails = down
	w.accounts.created = func() {
		if err := w.defs.Delete(w.as(w.owner), wf.ID); err != nil {
			t.Error(err)
		}
	}
	w.store.Enqueued()
	err = w.runs.Advance(context.Background(), started.ID)
	if !errors.Is(err, down) || errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("the step: %v; want the disable's error for River to retry", err)
	}
	if got := w.store.Retired(); !slices.Contains(got, w.accounts.made[0]) {
		t.Errorf("retired %v; want the account the step made", got)
	}
}

// lostAnswer is a store whose SetAccount fails after, or instead of,
// storing the account, as when the connection drops around the commit.
type lostAnswer struct {
	*workflowstest.Store
	stores bool
	err    error
}

func (s lostAnswer) SetAccount(ctx context.Context, workflowID, accountID uuid.UUID) (uuid.UUID, error) {
	if s.stores {
		if _, err := s.Store.SetAccount(ctx, workflowID, accountID); err != nil {
			return uuid.UUID{}, err
		}
	}
	return uuid.UUID{}, s.err
}

// When setting the account fails, the step re-reads the workflow: an
// account stored before the answer was lost is the workflow's and stays
// enabled; one not stored is disabled, and the retry makes another.
func TestAnAccountWhoseStoringFailedIsDisabledOnlyWhenNotStored(t *testing.T) {
	for name, stores := range map[string]bool{"stored, the answer lost": true, "not stored": false} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			lost := errors.New("connection lost")
			w.runs = runs.NewService(runs.Ports{
				Store: lostAnswer{Store: w.store, stores: stores, err: lost}, Definitions: w.defs, Chat: w.chat,
				Accounts: w.accounts, Audit: w.audit, Now: func() time.Time { return w.now },
				Limits: workflows.RunLimits{PerHour: 120, AtOnce: 10},
			})
			wf := w.create(commandPost)
			started, err := w.runs.Start(w.as(w.member), wf.ID, "")
			if err != nil {
				t.Fatal(err)
			}
			w.store.Enqueued()
			err = w.runs.Advance(context.Background(), started.ID)
			got, rerr := w.store.Workflow(context.Background(), wf.ID)
			if rerr != nil || len(w.accounts.made) != 1 {
				t.Fatalf("made %v, %v", w.accounts.made, rerr)
			}
			made := w.accounts.made[0]
			switch {
			case stores && (err != nil || got.AccountID != made || w.accounts.isDisabled(made) || len(w.chat.posted()) != 1):
				t.Errorf("the step: %v, stored %v, disabled %v, posted %d; want the stored account to post",
					err, got.AccountID, w.accounts.isDisabled(made), len(w.chat.posted()))
			case !stores && (!errors.Is(err, lost) || got.AccountID != (uuid.UUID{}) || !w.accounts.isDisabled(made)):
				t.Errorf("the step: %v, stored %v, disabled %v; want the error and the account disabled",
					err, got.AccountID, w.accounts.isDisabled(made))
			}
		})
	}
}
