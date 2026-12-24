// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasets_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets/datasetstest"
)

// Who reads the channel but is not chosen learns that a data set is
// restricted, and neither its name nor a row; not in the list either.
func TestOutsideChosenThereIsNoNameAndNoRow(t *testing.T) {
	f := newTeam(t)
	d := f.DataSet(f.ben, f.channel, datasetstest.Tickets(chosen(f.benID)))
	f.Write(f.ben, d.ID, map[string]any{"open": 1.0})
	if v := f.get(f.eve, d.ID); v.State != datasets.StateRestricted || v.Manages {
		t.Errorf("eve gets %+v", v)
	}
	if _, err := f.Service.Rows(f.eve, d.ID, uuid.UUID{}, 5); !errors.Is(err, datasets.ErrForbidden) {
		t.Errorf("eve's rows: %v", err)
	}
	if _, err := f.Service.Write(f.eve, d.ID, []map[string]any{{"open": 2.0}}); !errors.Is(err, datasets.ErrForbidden) {
		t.Errorf("eve writes: %v", err)
	}
	page, err := f.Service.List(f.eve, f.channel, uuid.UUID{}, 5)
	if err != nil || len(page.Items) != 0 {
		t.Errorf("eve lists %+v %v", page, err)
	}
	// The channel's owner manages it and still reads nothing of it.
	page, err = f.Service.List(f.ada, f.channel, uuid.UUID{}, 5)
	if err != nil || len(page.Items) != 1 || page.Items[0].State != datasets.StateRestricted || !page.Items[0].Manages {
		t.Errorf("ada lists %+v %v", page, err)
	}
	if _, err := f.Service.Rows(f.ada, d.ID, uuid.UUID{}, 5); !errors.Is(err, datasets.ErrForbidden) {
		t.Errorf("ada's rows: %v", err)
	}
	for name, c := range map[string]struct {
		people []uuid.UUID
		want   bool
	}{"ben": {[]uuid.UUID{f.benID}, true}, "ben and eve": {[]uuid.UUID{f.benID, f.eveID}, false}, "nobody": {nil, true}} {
		ok, err := f.Service.AllRead(t.Context(), d.DataSet, c.people)
		if err != nil || ok != c.want {
			t.Errorf("all of %s read it: %v %v", name, ok, err)
		}
	}
}

// A group's members are chosen while they are in it.
func TestAGroupIsChosen(t *testing.T) {
	f := newTeam(t)
	group := uuid.NewV7()
	f.Groups[group] = []uuid.UUID{f.eveID}
	readers := datasets.Settings{Audience: datasets.AudienceChosen, People: []uuid.UUID{f.adaID}, Groups: []uuid.UUID{group}}
	d := f.DataSet(f.ada, f.channel, datasetstest.Tickets(readers))
	if v := f.get(f.eve, d.ID); v.State != datasets.StateReady {
		t.Errorf("a member of the group gets %+v", v)
	}
	f.Groups[group] = nil
	if v := f.get(f.eve, d.ID); v.State != datasets.StateRestricted {
		t.Errorf("who left the group gets %+v", v)
	}
}

// Narrowing keeps every row and takes effect at once.
func TestNarrowingKeepsTheRows(t *testing.T) {
	f := newTeam(t)
	d := f.DataSet(f.ada, f.channel, datasetstest.Tickets(datasets.Settings{}))
	f.Write(f.ben, d.ID, map[string]any{"open": 1.0})
	narrow := datasets.AudienceChosen
	_, err := f.Service.Update(f.ada, d.ID, datasets.Change{Version: 1, Audience: &narrow, Readers: true, People: []uuid.UUID{f.adaID}})
	if err != nil {
		t.Fatal(err)
	}
	if rows := f.Rows(f.ada, d.ID); len(rows) != 1 {
		t.Errorf("rows %v", rows)
	}
	if v := f.get(f.ben, d.ID); v.State != datasets.StateRestricted {
		t.Errorf("ben gets %+v", v)
	}
}

// The channel's owner, outside chosen, takes over the workflow that fills
// a data set and lets themselves in: they see no row that was read with
// another's connection.
func TestTakingAWorkflowOverAndWideningShowsNoEarlierRow(t *testing.T) {
	f := newTeam(t)
	d := f.DataSet(f.ben, f.channel, datasetstest.Tickets(chosen(f.benID)))
	w := f.flow(f.ben, f.benID, d.ID)
	if _, err := f.Service.Fill(f.ben, fill(d.ID, w, 1.0)); err != nil {
		t.Fatal(err)
	}
	f.Owners[w] = f.adaID
	v, err := f.Service.Update(f.ada, d.ID, datasets.Change{Version: 1, Readers: true, People: []uuid.UUID{f.adaID, f.benID}})
	if err != nil || v.State != datasets.StateReady || v.Rows != 0 || !v.WrittenAt.IsZero() {
		t.Fatalf("widened: %+v %v", v, err)
	}
	if rows := f.Rows(f.ada, d.ID); len(rows) != 0 {
		t.Errorf("ada sees %v", rows)
	}
	// Nor in the history of the runs that wrote them.
	reads, err := readsRun(f.ada, f, w, d.ID, f.Now.Add(-1))
	if err != nil || reads {
		t.Errorf("ada reads the run: %v %v", reads, err)
	}
}

// Widening keeps the rows of who widened, and detaches the others'
// workflows: their next run writes nothing until its owner agrees.
func TestADetachedWorkflowWritesNothingUntilItsOwnerAgrees(t *testing.T) {
	f := newTeam(t)
	d := f.DataSet(f.ada, f.channel, datasetstest.Tickets(chosen(f.adaID, f.benID)))
	bens, adas := f.flow(f.ben, f.benID, d.ID), f.flow(f.ada, f.adaID, d.ID)
	for _, err := range []error{
		second(f.Service.Fill(f.ben, fill(d.ID, bens, 1.0))), second(f.Service.Fill(f.ada, fill(d.ID, adas, 2.0))),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	f.widen(f.ada, d.ID)
	if rows := f.Rows(f.eve, d.ID); len(rows) != 1 || rows[0]["open"] != 2.0 {
		t.Errorf("eve sees %v", rows)
	}
	if _, err := f.Service.Fill(f.ben, fill(d.ID, bens, 3.0)); !errors.Is(err, datasets.ErrDetached) {
		t.Errorf("detached: %v", err)
	}
	if v := f.get(f.eve, d.ID); v.Rows != 1 || v.Failure.Reason != datasets.ReasonDetached {
		t.Errorf("after the refused write: %+v", v)
	}
	// Saving the workflow again is no agreement.
	if err := f.Service.Connect(f.ben, bens, []uuid.UUID{d.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Service.Fill(f.ben, fill(d.ID, bens, 3.0)); !errors.Is(err, datasets.ErrDetached) {
		t.Errorf("saved again: %v", err)
	}
	if _, err := f.Service.Reattach(f.ada, d.ID, bens, 2); !errors.Is(err, datasets.ErrForbidden) {
		t.Errorf("another agrees: %v", err)
	}
	if _, err := f.Service.Reattach(f.ben, d.ID, bens, 1); !errors.Is(err, datasets.ErrStale) {
		t.Errorf("to earlier readers: %v", err)
	}
	if _, err := f.Service.Reattach(f.ben, d.ID, bens, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Service.Fill(f.ben, fill(d.ID, bens, 3.0)); err != nil {
		t.Errorf("agreed: %v", err)
	}
	if v := f.get(f.eve, d.ID); v.Rows != 2 || v.Failure.Reason != "" {
		t.Errorf("after the write: %+v", v)
	}
}

// readsRun reports whether the caller reads what a run of w that began at
// began wrote into a data set.
func readsRun(ctx context.Context, f team, w, id uuid.UUID, began time.Time) (bool, error) {
	since, reads, err := f.Service.ReadsRuns(ctx, w, []uuid.UUID{id})
	return reads && !began.Before(since), err
}

// A channel reads a run as a whole only when everyone there reads what it
// filled: not a set some are chosen for, nor another channel's.
func TestAChannelReadsWhatEveryoneThereReads(t *testing.T) {
	f := newTeam(t)
	open := f.DataSet(f.ada, f.channel, datasetstest.Tickets(datasets.Settings{})).ID
	named := f.DataSet(f.ada, f.channel, datasetstest.Tickets(chosen(f.adaID, f.benID))).ID
	w := f.flow(f.ada, f.adaID, open)
	if err := f.Service.Connect(f.ada, w, []uuid.UUID{open, named}); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		ids   []uuid.UUID
		place uuid.UUID
		want  bool
	}{
		"everyone's": {[]uuid.UUID{open}, f.channel, true},
		"none":       {nil, f.channel, true},
		"elsewhere":  {[]uuid.UUID{open}, uuid.NewV7(), false},
		"some's":     {[]uuid.UUID{open, named}, f.channel, false},
		"gone":       {[]uuid.UUID{uuid.NewV7()}, f.channel, false},
	} {
		_, got, err := f.Service.PlaceReadsRuns(t.Context(), w, c.ids, c.place)
		if err != nil || got != c.want {
			t.Errorf("%s: %v %v, want %v", name, got, err, c.want)
		}
	}
}

// What a workflow fetches while its owner has not agreed to the readers
// is shown to none of them, also not once the owner agrees.
func TestADetachedRunStaysHidden(t *testing.T) {
	f := newTeam(t)
	d := f.DataSet(f.ben, f.channel, datasetstest.Tickets(chosen(f.benID)))
	w := f.flow(f.ben, f.benID, d.ID)
	reads := func(name string, began time.Time, want bool) {
		t.Helper()
		got, err := readsRun(f.ada, f, w, d.ID, began)
		if err != nil || got != want {
			t.Errorf("%s: %v %v, want %v", name, got, err, want)
		}
	}
	if _, err := f.Service.Update(f.ada, d.ID, datasets.Change{Version: 1, Readers: true, People: []uuid.UUID{f.adaID, f.benID}}); err != nil {
		t.Fatal(err)
	}
	f.Now = f.Now.Add(time.Hour)
	detached := f.Now
	reads("while it is detached", detached, false)
	f.Now = f.Now.Add(time.Hour)
	if _, err := f.Service.Reattach(f.ben, d.ID, w, 2); err != nil {
		t.Fatal(err)
	}
	agreed := f.Now
	reads("once ben agreed", detached, false)
	reads("begun since", agreed, true)
	f.Now = f.Now.Add(time.Hour)
	if _, err := f.Service.Reattach(f.ben, d.ID, w, 2); err != nil {
		t.Fatal(err)
	}
	reads("ben agrees again", agreed, true)
	f.Owners[w] = f.eveID
	reads("another owns the workflow", agreed, false)
	delete(f.Owners, w)
	reads("nobody owns it", agreed, false)
	f.Owners[w] = f.benID
	if err := f.Service.Disconnect(t.Context(), w); err != nil {
		t.Fatal(err)
	}
	reads("the step is gone", agreed, false)
}

// Who saves another's workflow becomes its owner and has agreed to
// nothing: the data set says so, and offers them to agree.
func TestANewOwnerIsAskedToAgree(t *testing.T) {
	f := newTeam(t)
	d := f.DataSet(f.ada, f.channel, datasetstest.Tickets(datasets.Settings{}))
	w := f.flow(f.ben, f.benID, d.ID)
	f.Owners[w] = f.adaID
	if err := f.Service.Connect(f.ada, w, []uuid.UUID{d.ID}); err != nil {
		t.Fatal(err)
	}
	// Ada, whom it waits for, reads the workflow; ben does not any more.
	f.Names = map[[2]uuid.UUID]string{{f.adaID, w}: "Tickets every hour"}
	for person, want := range map[context.Context]datasets.Filling{
		f.ada: {Filler: datasets.Filler{WorkflowID: w}, Owner: f.adaID, Name: "Tickets every hour"},
		f.ben: {Filler: datasets.Filler{WorkflowID: w}, Owner: f.adaID},
	} {
		if v := f.get(person, d.ID); !slices.Equal(v.Fillers, []datasets.Filling{want}) {
			t.Errorf("fillers %+v, want %+v", v.Fillers, want)
		}
	}
	if _, err := f.Service.Fill(f.ada, fill(d.ID, w, 1.0)); !errors.Is(err, datasets.ErrDetached) {
		t.Errorf("before ada agrees: %v", err)
	}
	f.Now = f.Now.Add(time.Hour)
	if err := f.Service.RunFailed(t.Context(), w, f.Now); err != nil {
		t.Fatal(err)
	}
	if v := f.get(f.ada, d.ID); v.Failure.Reason != datasets.ReasonDetached {
		t.Errorf("after the run failed: %+v", v.Failure)
	}
	if _, err := f.Service.Reattach(f.ada, d.ID, w, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Service.Fill(f.ada, fill(d.ID, w, 1.0)); err != nil {
		t.Errorf("agreed: %v", err)
	}
}

// Only the workflow's owner agrees, read under the lock a new owner's
// Connect takes too: read before, the last owner could agree for them.
func TestTheLastOwnerNoLongerAgrees(t *testing.T) {
	f := newTeam(t)
	d := f.DataSet(f.ada, f.channel, datasetstest.Tickets(datasets.Settings{}))
	w := f.flow(f.ben, f.benID, d.ID)
	f.Owners[w] = f.adaID
	if err := f.Service.Connect(f.ada, w, []uuid.UUID{d.ID}); err != nil {
		t.Fatal(err)
	}
	f.Unlocked = nil
	if _, err := f.Service.Reattach(f.ben, d.ID, w, 1); !errors.Is(err, datasets.ErrForbidden) {
		t.Errorf("ben agrees: %v", err)
	}
	if len(f.Unlocked) != 0 {
		t.Errorf("the owner read outside the transaction: %v", f.Unlocked)
	}
	if v := f.get(f.ada, d.ID); v.Fillers[0].AgreedBy != (uuid.UUID{}) {
		t.Errorf("fillers %+v", v.Fillers)
	}
}

// Rows are removed in batches: more than one goes as well.
func TestWideningAndDeletingTakeEveryRow(t *testing.T) {
	f := newTeam(t)
	d := f.DataSet(f.ada, f.channel, datasetstest.Tickets(chosen(f.adaID, f.benID)))
	many := slices.Repeat([]map[string]any{{"open": 1.0}}, datasets.MaxRowsPerWrite)
	for range 2 {
		if _, err := f.Service.Write(f.ben, d.ID, many); err != nil {
			t.Fatal(err)
		}
	}
	f.Write(f.ada, d.ID, map[string]any{"open": 2.0})
	f.widen(f.ada, d.ID)
	if v := f.get(f.ada, d.ID); v.Rows != 1 {
		t.Errorf("widened: %d rows", v.Rows)
	}
	if err := f.Service.Delete(f.ada, d.ID); err != nil {
		t.Fatal(err)
	}
}

// A new owner of a workflow agreed to nothing yet, so it is detached.
func TestAnotherOwnerDetachesAWorkflow(t *testing.T) {
	f := newTeam(t)
	d := f.DataSet(f.ada, f.channel, datasetstest.Tickets(datasets.Settings{}))
	w := f.flow(f.ben, f.benID, d.ID)
	if _, err := f.Service.Fill(f.eve, fill(d.ID, w, 1.0)); !errors.Is(err, datasets.ErrDetached) {
		t.Errorf("as its new owner: %v", err)
	}
}

func second(_ datasets.Filled, err error) error { return err }

// What a run wrote is read only by who reads the channel now, with a key
// that reaches it, and of the setting own by nobody.
func TestARunsDataNeedsTheChannel(t *testing.T) {
	f := newTeam(t)
	everyone := f.DataSet(f.ada, f.channel, datasetstest.Tickets(datasets.Settings{})).ID
	named := f.DataSet(f.ada, f.channel, datasetstest.Tickets(chosen(f.adaID, f.zoeID))).ID
	own := f.DataSet(f.ada, f.channel, datasetstest.Tickets(datasets.Settings{})).ID
	d, err := f.Store.DataSet(t.Context(), own)
	if err != nil {
		t.Fatal(err)
	}
	d.Audience = datasets.AudienceOwn
	if err := f.Store.InTx(t.Context(), func(ctx context.Context, tx datasets.Store) error { return tx.Update(ctx, d) }); err != nil {
		t.Fatal(err)
	}
	p, err := identity.PrincipalFrom(f.ada)
	if err != nil {
		t.Fatal(err)
	}
	p.Channels = []uuid.UUID{uuid.NewV7()}
	key := identity.WithPrincipal(t.Context(), p)
	w := f.flow(f.ada, f.adaID, everyone)
	if err := f.Service.Connect(f.ada, w, []uuid.UUID{everyone, named, own}); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		as   context.Context
		id   uuid.UUID
		want bool
	}{
		"a member":                             {f.ben, everyone, true},
		"who is chosen":                        {f.ada, named, true},
		"who never was in the channel":         {f.zoe, everyone, false},
		"who is chosen, but not in it":         {f.zoe, named, false},
		"a key limited to another channel":     {key, everyone, false},
		"the setting own, which shares no row": {f.ada, own, false},
	} {
		got, err := readsRun(c.as, f, w, c.id, f.Now)
		if err != nil || got != c.want {
			t.Errorf("%s: %v %v, want %v", name, got, err, c.want)
		}
	}
}
