// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasets_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets/datasetstest"
)

// A step done twice writes once; the row keeps whose rights and which
// workflow wrote it.
func TestAStepWritesOnce(t *testing.T) {
	f := newTeam(t)
	d := f.DataSet(f.ada, f.channel, datasetstest.Tickets(datasets.Settings{}))
	w := f.flow(f.ben, f.benID, d.ID)
	in := fill(d.ID, w, "4")
	for range 2 {
		out, err := f.Service.Fill(f.ben, in)
		if err != nil || out.Rows != 1 || out.Waits {
			t.Errorf("filled %+v %v", out, err)
		}
	}
	page, err := f.Service.Rows(f.ada, d.ID, uuid.UUID{}, 5)
	if err != nil || len(page.Items) != 1 || page.Items[0].By != f.benID || page.Items[0].WorkflowID != w {
		t.Errorf("rows %+v %v", page, err)
	}
	if v := f.get(f.ada, d.ID); len(v.Fillers) != 1 || v.Fillers[0].WorkflowID != w || v.Fillers[0].AgreedBy != f.benID {
		t.Errorf("fillers %+v", v.Fillers)
	}
}

// A workflow is saved only with a data set its owner may fill, and
// columns it has.
func TestWhatAWorkflowMayFill(t *testing.T) {
	f := newTeam(t)
	open := f.DataSet(f.ada, f.channel, datasetstest.Tickets(datasets.Settings{})).ID
	mine := f.DataSet(f.ada, f.channel, datasetstest.Tickets(chosen(f.adaID))).ID
	keyed := f.DataSet(f.ada, f.channel, datasetstest.Keyed()).ID
	for name, c := range map[string]struct {
		id      uuid.UUID
		columns []string
		want    error
	}{
		"its columns":         {open, []string{"open", "day"}, nil},
		"an unknown column":   {open, []string{"x"}, datasets.ErrInvalidInput},
		"without the key":     {keyed, []string{"open"}, datasets.ErrInvalidInput},
		"for others' eyes":    {mine, []string{"open"}, datasets.ErrForbidden},
		"one that is no more": {uuid.NewV7(), nil, datasets.ErrNotFound},
	} {
		if err := f.Service.CheckFill(f.ben, c.id, c.columns); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}

// A run that failed before it wrote is the data set's last failure; the
// next write clears it. A workflow that is gone fills nothing.
func TestTheLastFailureIsKept(t *testing.T) {
	f := newTeam(t)
	d := f.DataSet(f.ada, f.channel, datasetstest.Tickets(datasets.Settings{}))
	w := f.flow(f.ada, f.adaID, d.ID)
	if err := f.Service.RunFailed(t.Context(), w, f.Now); err != nil {
		t.Fatal(err)
	}
	if v := f.get(f.ben, d.ID); v.Failure != (datasets.Failure{At: f.Now, Reason: datasets.ReasonFailed}) {
		t.Errorf("failure %+v", v.Failure)
	}
	if _, err := f.Service.Fill(f.ada, fill(d.ID, w, "many")); !errors.Is(err, datasets.ErrInvalidInput) {
		t.Errorf("a word for a number: %v", err)
	}
	if v := f.get(f.ben, d.ID); v.Failure.Reason != datasets.ReasonInvalid {
		t.Errorf("failure %+v", v.Failure)
	}
	if _, err := f.Service.Fill(f.ada, fill(d.ID, w, 1.0)); err != nil {
		t.Fatal(err)
	}
	if v := f.get(f.ben, d.ID); v.Failure.Reason != "" {
		t.Errorf("failure %+v", v.Failure)
	}
	// A run that wrote, or was refused, before it failed has said so.
	began := f.Now
	f.Now = f.Now.Add(time.Second)
	if _, err := f.Service.Fill(f.ada, fill(d.ID, w, 1.0)); err != nil {
		t.Fatal(err)
	}
	f.Now = f.Now.Add(time.Second)
	if err := f.Service.RunFailed(t.Context(), w, began); err != nil {
		t.Fatal(err)
	}
	if v := f.get(f.ben, d.ID); v.Failure.Reason != "" {
		t.Errorf("it wrote: failure %+v", v.Failure)
	}
	if _, err := f.Service.Fill(f.ada, fill(d.ID, w, "many")); !errors.Is(err, datasets.ErrInvalidInput) {
		t.Errorf("a word for a number: %v", err)
	}
	if err := f.Service.RunFailed(t.Context(), w, began); err != nil {
		t.Fatal(err)
	}
	if v := f.get(f.ben, d.ID); v.Failure.Reason != datasets.ReasonInvalid {
		t.Errorf("it was refused: failure %+v", v.Failure)
	}
	if err := f.Service.Disconnect(t.Context(), w); err != nil {
		t.Fatal(err)
	}
	if v := f.get(f.ben, d.ID); len(v.Fillers) != 0 || v.Rows != 2 {
		t.Errorf("once the workflow is gone: %+v", v)
	}
}

// A workflow that proposes waits with its first write until a person who
// may write there accepts it; later ones of the same columns go through,
// others ask again.
func TestTheFirstWriteWaitsForAPerson(t *testing.T) {
	f := newTeam(t)
	d := f.DataSet(f.ada, f.channel, datasetstest.Tickets(chosen(f.adaID, f.benID)))
	w := f.flow(f.ada, f.adaID, d.ID)
	first := fill(d.ID, w, 1.0)
	first.Propose = true
	waits := func(in datasets.Fill, want bool) {
		t.Helper()
		out, err := f.Service.Fill(f.ada, in)
		if err != nil || out.Waits != want {
			t.Errorf("filled %+v %v, want it to wait: %v", out, err, want)
		}
	}
	waits(first, true)
	if rows := f.Rows(f.ada, d.ID); len(rows) != 0 {
		t.Errorf("written before the yes: %v", rows)
	}
	for name, c := range map[string]struct {
		as     context.Context
		writes int
		err    error
	}{"ben": {f.ben, 1, nil}, "eve": {f.eve, 0, datasets.ErrNotFound}} {
		list, err := f.Service.WaitingWrites(c.as, uuid.UUID{}, time.Time{}, uuid.UUID{}, 5)
		if err != nil || len(list) != c.writes {
			t.Errorf("waiting for %s: %+v %v", name, list, err)
		}
		if _, err := f.Service.WaitingWrite(c.as, first.EffectID); !errors.Is(err, c.err) {
			t.Errorf("%s's: %v", name, err)
		}
	}
	f.Agents[f.benID] = true
	if err := f.Service.Decide(f.ben, first.EffectID, true); !errors.Is(err, datasets.ErrNotFound) {
		t.Errorf("an agent accepts: %v", err)
	}
	delete(f.Agents, f.benID)
	if err := f.Service.Decide(f.ben, first.EffectID, true); err != nil || !slices.Equal(f.Woken, []uuid.UUID{first.EffectID}) {
		t.Fatalf("accepted: %v, woke %v", err, f.Woken)
	}
	waits(first, false)
	next := fill(d.ID, w, 2.0)
	next.Propose = true
	waits(next, false)
	other := fill(d.ID, w, 3.0)
	other.Propose, other.Rows = true, []map[string]any{{"note": "x"}}
	waits(other, true)
	if err := f.Service.Decide(f.ada, other.EffectID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Service.Fill(f.ada, other); !errors.Is(err, datasets.ErrRejected) {
		t.Errorf("rejected: %v", err)
	}
	if v := f.get(f.ada, d.ID); v.Rows != 2 || v.Failure.Reason != datasets.ReasonRejected {
		t.Errorf("in the end: %+v", v)
	}
}

// Who accepts a write sees all its rows, and only those are let through.
func TestAPersonAcceptsTheRowsTheySee(t *testing.T) {
	f := newTeam(t)
	d := f.DataSet(f.ada, f.channel, datasetstest.Tickets(datasets.Settings{}))
	in := fill(d.ID, f.flow(f.ada, f.adaID, d.ID), 0.0)
	in.Propose, in.Rows = true, nil
	for i := range datasets.PreviewRows + 2 {
		in.Rows = append(in.Rows, map[string]any{"open": float64(i)})
	}
	if out, err := f.Service.Fill(f.ada, in); err != nil || !out.Waits {
		t.Fatalf("filled %+v %v", out, err)
	}
	list, err := f.Service.WaitingWrites(f.ben, f.channel, time.Time{}, uuid.UUID{}, 5)
	if err != nil || len(list) != 1 || len(list[0].Rows) != datasets.PreviewRows || list[0].Count != len(in.Rows) {
		t.Errorf("listed %+v %v", list, err)
	}
	w, err := f.Service.WaitingWrite(f.ben, in.EffectID)
	if err != nil || len(w.Rows) != len(in.Rows) || w.Rows[11]["open"] != 11.0 {
		t.Errorf("to decide on: %+v %v", w, err)
	}
	if err := f.Service.Decide(f.ben, in.EffectID, true); err != nil {
		t.Fatal(err)
	}
	other := in
	other.Rows = slices.Clone(in.Rows)
	other.Rows[11] = map[string]any{"open": 99.0}
	if _, err := f.Service.Fill(f.ada, other); !errors.Is(err, datasets.ErrInvalidInput) || len(f.Rows(f.ada, d.ID)) != 0 {
		t.Errorf("another row in the write that was accepted: %v", err)
	}
	if out, err := f.Service.Fill(f.ada, in); err != nil || out.Rows != len(in.Rows) {
		t.Errorf("the rows that were accepted: %+v %v", out, err)
	}
}

// Other readers take back what waits: it was asked for fewer eyes.
func TestWideningTakesBackWhatWaits(t *testing.T) {
	f := newTeam(t)
	d := f.DataSet(f.ada, f.channel, datasetstest.Tickets(chosen(f.adaID, f.benID)))
	in := fill(d.ID, f.flow(f.ben, f.benID, d.ID), 1.0)
	in.Propose = true
	if _, err := f.Service.Fill(f.ben, in); err != nil {
		t.Fatal(err)
	}
	f.widen(f.ada, d.ID)
	if _, err := f.Service.WaitingWrite(f.ada, in.EffectID); !errors.Is(err, datasets.ErrNotFound) {
		t.Errorf("still waits: %v", err)
	}
}

// The list of what waits asks for each channel once, however many writes
// wait there, and shows what the caller may decide alone.
func TestTheListOfWaitingWritesAsksOncePerChannel(t *testing.T) {
	f := newTeam(t)
	var want []uuid.UUID
	propose := func(d datasets.View) uuid.UUID {
		t.Helper()
		in := fill(d.ID, f.flow(f.ada, f.adaID, d.ID), 1.0)
		in.Propose = true
		f.Now = f.Now.Add(time.Second)
		if _, err := f.Service.Fill(f.ada, in); err != nil {
			t.Fatal(err)
		}
		return in.EffectID
	}
	for range 2 {
		d := f.DataSet(f.ada, f.channel, datasetstest.Tickets(datasets.Settings{}))
		want = append(want, propose(d), propose(d))
	}
	propose(f.DataSet(f.ada, f.channel, datasetstest.Tickets(chosen(f.adaID))))
	elsewhere := f.Channel(f.ada, "else", chat.KindPrivate).ID
	propose(f.DataSet(f.ada, elsewhere, datasetstest.Tickets(datasets.Settings{})))
	f.ChannelReads = 0
	list, err := f.Service.WaitingWrites(f.ben, uuid.UUID{}, time.Time{}, uuid.UUID{}, 10)
	got := make([]uuid.UUID, len(list))
	for i, w := range list {
		got[i] = w.ID
	}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("listed %v %v, want %v", got, err, want)
	}
	if f.ChannelReads != 2 {
		t.Errorf("read a channel %d times for 2 channels", f.ChannelReads)
	}
}

// Nobody accepts a write whose run ended: later rows would pass unseen.
// The next run's write waits in its place.
func TestAWriteWaitsNoLongerThanItsRun(t *testing.T) {
	f := newTeam(t)
	d := f.DataSet(f.ada, f.channel, datasetstest.Tickets(datasets.Settings{}))
	w := f.flow(f.ada, f.adaID, d.ID)
	propose := func(open float64) datasets.Fill {
		t.Helper()
		in := fill(d.ID, w, open)
		in.Propose = true
		if out, err := f.Service.Fill(f.ada, in); err != nil || !out.Waits {
			t.Fatalf("filled %+v %v", out, err)
		}
		return in
	}
	dead := propose(1.0)
	f.Ended[dead.EffectID] = true
	list, err := f.Service.WaitingWrites(f.ben, uuid.UUID{}, time.Time{}, uuid.UUID{}, 5)
	if err != nil || len(list) != 0 {
		t.Errorf("listed %+v %v", list, err)
	}
	if err := f.Service.Decide(f.ben, dead.EffectID, true); !errors.Is(err, datasets.ErrNotFound) {
		t.Errorf("accepted: %v", err)
	}
	next := propose(2.0)
	if got, err := f.Service.WaitingWrite(f.ben, next.EffectID); err != nil || got.Rows[0]["open"] != 2.0 {
		t.Errorf("the next run's: %+v %v", got, err)
	}
	for range 2 { // the second time there is none
		if err := f.Service.Withdraw(t.Context(), next.EffectID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.Service.WaitingWrite(f.ben, next.EffectID); !errors.Is(err, datasets.ErrNotFound) {
		t.Errorf("withdrawn: %v", err)
	}
	old := propose(3.0)
	f.Now = f.Now.Add(time.Hour)
	if _, err := f.Service.Expire(t.Context(), f.Now, f.channel); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Service.WaitingWrite(f.ben, old.EffectID); !errors.Is(err, datasets.ErrNotFound) {
		t.Errorf("past the retention: %v", err)
	}
	// Its run still waits, and looks again: it ends instead of asking anew.
	if _, err := f.Service.Fill(f.ada, old); !errors.Is(err, datasets.ErrRejected) {
		t.Errorf("the run looks again: %v", err)
	}
	if _, err := f.Service.WaitingWrite(f.ben, old.EffectID); !errors.Is(err, datasets.ErrNotFound) {
		t.Errorf("waits again: %v", err)
	}
}
