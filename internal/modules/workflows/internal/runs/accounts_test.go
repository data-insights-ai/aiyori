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

// An account the retirement cannot disable yet is not left behind: the
// job fails with the error, so River retries it until it is done.
func TestAnAccountTheRetirementCannotDisableYetIsRetriedUntilDone(t *testing.T) {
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
	if err := w.runs.Advance(context.Background(), started.ID); err != nil {
		t.Fatal(err)
	}
	made := w.accounts.made[0]
	if got := w.store.Retired(); !slices.Contains(got, workflowstest.Retirement{AccountID: made, WorkflowID: wf.ID}) {
		t.Fatalf("retired %v; want the account the step made", got)
	}
	if err := w.runs.Retire(context.Background(), made, wf.ID); !errors.Is(err, down) {
		t.Errorf("the job: %v; want the disable's error for River to retry", err)
	}
	w.accounts.disableFails = nil
	if err := w.runs.Retire(context.Background(), made, wf.ID); err != nil || !w.accounts.isDisabled(made) {
		t.Errorf("the retry: %v, disabled %v", err, w.accounts.isDisabled(made))
	}
}

// The retirement keeps an account its workflow has: a step hands over
// one whose storing it could not confirm, and the write may have
// committed. Another workflow's account it retires.
func TestTheRetirementKeepsAnAccountItsWorkflowHas(t *testing.T) {
	w := newWorld(t)
	wf := w.create(commandPost)
	other := w.create(`{"trigger":{"kind":"command"},"steps":[{"id":"say","kind":"post","text":"Hi"}]}`)
	account := uuid.NewV7()
	if _, err := w.store.SetAccount(context.Background(), wf.ID, account); err != nil {
		t.Fatal(err)
	}
	if err := w.runs.Retire(context.Background(), account, wf.ID); err != nil || w.accounts.isDisabled(account) {
		t.Errorf("retire: %v, disabled %v; want it kept", err, w.accounts.isDisabled(account))
	}
	if err := w.runs.Retire(context.Background(), account, other.ID); err != nil || !w.accounts.isDisabled(account) {
		t.Errorf("retire for another workflow: %v, disabled %v; want it disabled", err, w.accounts.isDisabled(account))
	}
}

// lostAnswer is a store whose SetAccount fails after, or instead of,
// storing the account, as when the connection drops around the commit;
// with readFails, reading the workflow after that fails too.
type lostAnswer struct {
	*workflowstest.Store
	stores, readFails bool
	err               error
	set               *bool
}

func (s lostAnswer) SetAccount(ctx context.Context, workflowID, accountID uuid.UUID) (uuid.UUID, error) {
	*s.set = true
	if s.stores {
		if _, err := s.Store.SetAccount(ctx, workflowID, accountID); err != nil {
			return uuid.UUID{}, err
		}
	}
	return uuid.UUID{}, s.err
}

func (s lostAnswer) Workflow(ctx context.Context, id uuid.UUID) (workflows.Workflow, error) {
	if *s.set && s.readFails {
		return workflows.Workflow{}, s.err
	}
	return s.Store.Workflow(ctx, id)
}

// When setting the account fails, the step re-reads the workflow: an
// account stored before the answer was lost is the workflow's and is
// used. One not stored, or whose storing the step cannot confirm, goes
// to the retirement, which disables it only when no workflow has it, and
// the step fails for River to retry it.
func TestAnAccountWhoseStoringFailedIsRetiredOnlyWhenNotStored(t *testing.T) {
	for name, c := range map[string]lostAnswer{
		"stored, the answer lost":       {stores: true},
		"not stored":                    {},
		"stored, the re-read fails":     {stores: true, readFails: true},
		"not stored, the re-read fails": {readFails: true},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			err := w.stepLosingTheAnswer(c)
			made := w.accounts.made[0]
			confirmed := c.stores && !c.readFails
			retired := w.store.Retired()
			if confirmed != (err == nil) || confirmed == slices.Contains(workflowstest.Accounts(retired), made) {
				t.Fatalf("the step: %v, retired %v; want the account used only when confirmed, else handed over", err, retired)
			}
			for _, r := range retired {
				if err := w.runs.Retire(context.Background(), r.AccountID, r.WorkflowID); err != nil {
					t.Fatal(err)
				}
			}
			if w.accounts.isDisabled(made) == c.stores {
				t.Errorf("disabled %v; want it disabled only when no workflow has it", w.accounts.isDisabled(made))
			}
		})
	}
}

// stepLosingTheAnswer runs a workflow's first step on a store like c,
// failing with connection lost, and returns the step's error.
func (w *world) stepLosingTheAnswer(c lostAnswer) error {
	w.t.Helper()
	c.Store, c.err, c.set = w.store, errors.New("connection lost"), new(false)
	w.runs = runs.NewService(runs.Ports{
		Store: c, Definitions: w.defs, Chat: w.chat, Accounts: w.accounts, Audit: w.audit,
		Now: func() time.Time { return w.now },
	})
	wf := w.create(commandPost)
	started, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		w.t.Fatal(err)
	}
	w.store.Enqueued()
	err = w.runs.Advance(context.Background(), started.ID)
	if len(w.accounts.made) != 1 {
		w.t.Fatalf("made %v", w.accounts.made)
	}
	return err
}

// postOnce runs the command workflow once and returns its posts' author.
func (w *world) postOnce(workflowID uuid.UUID) uuid.UUID {
	w.t.Helper()
	before := len(w.chat.posted())
	started, err := w.runs.Start(w.as(w.member), workflowID, "")
	if err != nil {
		w.t.Fatal(err)
	}
	w.work()
	posts := w.chat.posted()
	if d := w.run(started.ID); d.State != workflows.RunSucceeded || len(posts) == before {
		w.t.Fatalf("the run: %s %s", d.State, d.Error)
	}
	return posts[len(posts)-1].author
}

// setEnabled enables or pauses the workflow as its owner, and
// returns why it could not.
func (w *world) setEnabled(workflowID uuid.UUID, enabled bool) error {
	w.t.Helper()
	got, err := w.defs.Get(w.as(w.owner), workflowID)
	if err != nil {
		w.t.Fatal(err)
	}
	_, err = w.defs.Update(w.as(w.owner), workflowID, workflows.Change{Version: got.Version, Enabled: &enabled})
	return err
}

// An admin's disabling of a workflow's account holds: a step that finds
// it disabled pauses the workflow, and enabling the workflow is refused,
// also when the account was disabled while it was paused, until an admin
// enables the account again. No new account gets around it.
func TestAWorkflowWhoseAccountIsDisabledStaysPausedUntilTheAccountIsEnabled(t *testing.T) {
	for name, stepFindsIt := range map[string]bool{"found by a step": true, "disabled while paused": false} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			wf := w.create(commandPost)
			account := w.postOnce(wf.ID)
			w.disableAccount(wf.ID, account, stepFindsIt)
			if err := w.setEnabled(wf.ID, true); !errors.Is(err, workflows.ErrConflict) {
				t.Errorf("enabling with the account disabled: %v; want a conflict", err)
			}
			w.accounts.enable(account)
			if err := w.setEnabled(wf.ID, true); err != nil {
				t.Fatal(err)
			}
			w.now = w.now.Add(1)
			if got := w.postOnce(wf.ID); got != account || len(w.accounts.made) != 1 {
				t.Errorf("posted as %v, made %v; want the same account", got, w.accounts.made)
			}
		})
	}
}

// disableAccount disables the workflow's account as an admin would:
// while the workflow is paused, or before a run whose step finds it so.
func (w *world) disableAccount(workflowID, account uuid.UUID, stepFindsIt bool) {
	w.t.Helper()
	if !stepFindsIt {
		if err := w.setEnabled(workflowID, false); err != nil {
			w.t.Fatal(err)
		}
		w.accounts.disable(account)
		return
	}
	w.accounts.disable(account)
	w.now = w.now.Add(1)
	if _, err := w.runs.Start(w.as(w.member), workflowID, ""); err != nil {
		w.t.Fatal(err)
	}
	w.work()
}
