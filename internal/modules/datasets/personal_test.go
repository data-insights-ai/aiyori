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
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets/datasetstest"
)

func (f team) held(scope records.HeldScope, hold chat.Hold) []datasets.KeptRow {
	f.T.Helper()
	rows, err := f.Service.HeldRows(f.T.Context(), hold, scope, f.channel, uuid.UUID{})
	if err != nil {
		f.T.Fatal(err)
	}
	return rows
}

// A legal hold keeps what is replaced, removed or deleted, whatever the
// setting; once released, the sweep drops the copies.
func TestAHoldKeepsWhatGoes(t *testing.T) {
	f := newTeam(t)
	f.Scope = records.HeldScope{Channels: []uuid.UUID{f.channel}}
	in := datasetstest.Keyed()
	in.Settings = chosen(f.adaID)
	d := f.DataSet(f.ada, f.channel, in)
	f.Write(f.ada, d.ID, map[string]any{"queue": "a", "open": 1.0})
	f.Write(f.ada, d.ID, map[string]any{"queue": "a", "open": 2.0})
	rows := f.held(f.Scope, chat.Hold{})
	if len(rows) != 2 || rows[0].RemovedAt.IsZero() || !rows[1].RemovedAt.IsZero() || rows[0].Name != d.Name {
		t.Errorf("held %+v", rows)
	}
	if err := f.Service.Delete(f.ada, d.ID); err != nil {
		t.Fatal(err)
	}
	if rows = f.held(f.Scope, chat.Hold{}); len(rows) != 2 || rows[1].RemovedAt.IsZero() {
		t.Errorf("held once deleted %+v", rows)
	}
	if err := f.Service.ReleaseKept(t.Context()); err != nil || len(f.held(f.Scope, chat.Hold{})) != 2 {
		t.Errorf("a sweep while it holds: %v", err)
	}
	covers := f.Scope
	f.Scope = records.HeldScope{}
	if err := f.Service.ReleaseKept(t.Context()); err != nil || len(f.held(covers, chat.Hold{})) != 0 {
		t.Errorf("a sweep once released: %v", err)
	}
}

// Retention drops old rows, but for those a hold covers.
func TestRetention(t *testing.T) {
	f := newTeam(t)
	d := f.DataSet(f.ada, f.channel, datasetstest.Tickets(datasets.Settings{}))
	f.Write(f.ada, d.ID, map[string]any{"open": 1.0})
	f.Write(f.ben, d.ID, map[string]any{"open": 2.0})
	f.Now = f.Now.Add(time.Hour)
	f.Write(f.ada, d.ID, map[string]any{"open": 3.0})
	f.Scope = records.HeldScope{Custodians: []uuid.UUID{f.benID}}
	if n, err := f.Service.Expire(t.Context(), f.Now, uuid.NewV7()); err != nil || n != 0 {
		t.Errorf("another channel: %d %v", n, err)
	}
	n, err := f.Service.Expire(t.Context(), f.Now, uuid.UUID{})
	if rows := f.Rows(f.ada, d.ID); err != nil || n != 1 || len(rows) != 2 || rows[1]["open"] != 2.0 {
		t.Errorf("expired %d %v, left %v", n, err, rows)
	}
}

// A person's export has the data sets they created and the rows their
// rights wrote; erasing drops their name and keeps the rows, a held one
// with its name.
func TestAPersonsDataAndErasure(t *testing.T) {
	f := newTeam(t)
	d := f.DataSet(f.ben, f.channel, datasetstest.Tickets(datasets.Settings{}))
	f.Write(f.ben, d.ID, map[string]any{"open": 1.0})
	f.Write(f.ada, d.ID, map[string]any{"open": 2.0})
	written := func() int {
		n := 0
		for _, err := range f.Service.RowsBy(t.Context(), f.benID) {
			if err != nil {
				t.Fatal(err)
			}
			n++
		}
		return n
	}
	created, err := f.Service.CreatedBy(t.Context(), f.benID)
	if err != nil || len(created) != 1 || created[0].ID != d.ID || created[0].State != datasets.StateReady || written() != 1 {
		t.Errorf("created %+v %v, wrote %d", created, err, written())
	}
	f.Scope = records.HeldScope{Custodians: []uuid.UUID{f.benID}}
	if err := f.Service.ErasePerson(t.Context(), f.benID); err != nil || written() != 1 {
		t.Errorf("erased while held: %v, wrote %d", err, written())
	}
	f.Scope = records.HeldScope{}
	if err := f.Service.ErasePerson(t.Context(), f.benID); err != nil || written() != 0 {
		t.Errorf("erased: %v, wrote %d", err, written())
	}
	page, err := f.Service.Rows(f.ada, d.ID, uuid.UUID{}, 5)
	named := slices.ContainsFunc(page.Items, func(r datasets.Row) bool { return r.By == f.benID })
	if err != nil || len(page.Items) != 2 || named || f.get(f.ada, d.ID).CreatedBy != (uuid.UUID{}) {
		t.Errorf("left %+v %v", page, err)
	}
}

// A write that waits is a person's data as a written row is: a hold keeps
// its rows however it ends.
func TestAHoldKeepsWhatWaits(t *testing.T) {
	for name, end := range map[string]func(f team, d datasets.View, w, id uuid.UUID) error{
		"its run ended": func(f team, _ datasets.View, _, id uuid.UUID) error { return f.Service.Withdraw(t.Context(), id) },
		"a new owner": func(f team, d datasets.View, w, _ uuid.UUID) error {
			return f.Service.Connect(f.ada, w, []uuid.UUID{d.ID})
		},
		"the workflow is gone": func(f team, _ datasets.View, w, _ uuid.UUID) error { return f.Service.Disconnect(t.Context(), w) },
		"rejected":             func(f team, _ datasets.View, _, id uuid.UUID) error { return f.Service.Decide(f.ada, id, false) },
		"accepted, then deleted": func(f team, d datasets.View, _, id uuid.UUID) error {
			return errors.Join(f.Service.Decide(f.ada, id, true), f.Service.Delete(f.ada, d.ID))
		},
		"other readers": func(f team, d datasets.View, _, _ uuid.UUID) error {
			f.widen(f.ada, d.ID)
			return nil
		},
		"deleted": func(f team, d datasets.View, _, _ uuid.UUID) error { return f.Service.Delete(f.ada, d.ID) },
		"the next run's": func(f team, d datasets.View, w, id uuid.UUID) error {
			f.Ended[id] = true
			in := fill(d.ID, w, 2.0)
			in.Propose = true
			_, err := f.Service.Fill(f.ben, in)
			return err
		},
	} {
		f := newTeam(t)
		if rows := f.endHeld(records.HeldScope{}, end); len(rows) != 0 {
			t.Errorf("%s, without a hold: kept %+v", name, rows)
		}
		rows := f.endHeld(records.HeldScope{Custodians: []uuid.UUID{f.benID}}, end)
		if len(rows) != 1 || rows[0].Cells["open"] != 1.0 || rows[0].By != f.benID || rows[0].RemovedAt.IsZero() {
			t.Errorf("%s: kept %+v", name, rows)
		}
	}
}

// endHeld has a write of ben's workflow wait and end under scope: what the
// holds then keep of it.
func (f team) endHeld(scope records.HeldScope, end func(f team, d datasets.View, w, id uuid.UUID) error) []datasets.KeptRow {
	f.T.Helper()
	d := f.DataSet(f.ada, f.channel, datasetstest.Tickets(chosen(f.adaID, f.benID)))
	w := f.flow(f.ben, f.benID, d.ID)
	in := fill(d.ID, w, 1.0)
	in.Propose = true
	if _, err := f.Service.Fill(f.ben, in); err != nil {
		f.T.Fatal(err)
	}
	f.Scope = scope
	if err := end(f, d, w, in.EffectID); err != nil {
		f.T.Fatal(err)
	}
	rows := f.held(records.HeldScope{Custodians: []uuid.UUID{f.benID}}, chat.Hold{})
	return slices.DeleteFunc(rows, func(r datasets.KeptRow) bool { return r.Waits })
}

// erased is one account identity erased.
type erased uuid.UUID

// ErasedAfter implements identity.Erasures.
func (e erased) ErasedAfter(_ context.Context, after uuid.UUID, _ int) ([]uuid.UUID, error) {
	if after == uuid.UUID(e) {
		return nil, nil
	}
	return []uuid.UUID{uuid.UUID(e)}, nil
}

// AccountsOf implements identity.Erasures.
func (erased) AccountsOf(context.Context, []uuid.UUID) ([]identity.User, error) { return nil, nil }

// What named a person again after their erasure, as a request still under
// way does, goes with the next sweep, even while a hold keeps their rows.
func TestTheSweepForgetsAllThatNamesAnErasedPerson(t *testing.T) {
	f := newTeam(t)
	d := f.DataSet(f.ben, f.channel, datasetstest.Tickets(chosen(f.benID, f.adaID)))
	f.flow(f.ben, f.benID, d.ID)
	if err := f.Store.Agree(t.Context(), d.ID, f.benID, "a source", f.Now); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.SetPolicy(t.Context(), datasets.Policy{Version: 1, UpdatedBy: f.benID}, 0); err != nil {
		t.Fatal(err)
	}
	f.Scope = records.HeldScope{Custodians: []uuid.UUID{f.benID}}
	if err := f.Service.ForgetErased(t.Context(), erased(f.benID)); err != nil {
		t.Fatal(err)
	}
	named, err := f.Store.NamedPeople(t.Context(), uuid.UUID{}, 5)
	if err != nil || !slices.Equal(named, []uuid.UUID{f.adaID}) {
		t.Errorf("still named: %v %v, want only %s", named, err, f.adaID)
	}
}

// An erasure leaves a held person's name on the write that waits, so the
// sweep finds the hold; it goes once no hold covers it.
func TestAnErasureWaitsForTheHoldOnWhatWaits(t *testing.T) {
	f := newTeam(t)
	d := f.DataSet(f.ada, f.channel, datasetstest.Tickets(datasets.Settings{}))
	in := fill(d.ID, f.flow(f.ben, f.benID, d.ID), 1.0)
	in.Propose = true
	if _, err := f.Service.Fill(f.ben, in); err != nil {
		t.Fatal(err)
	}
	by := func(want uuid.UUID) {
		t.Helper()
		w, err := f.Store.PendingByID(t.Context(), in.EffectID)
		if err != nil || w.By != want {
			t.Errorf("waits by %s %v, want %s", w.By, err, want)
		}
	}
	f.Scope = records.HeldScope{Custodians: []uuid.UUID{f.benID}}
	if err := f.Service.ErasePerson(t.Context(), f.benID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Service.Expire(t.Context(), f.Now.Add(time.Hour), uuid.UUID{}); err != nil {
		t.Fatal(err)
	}
	by(f.benID)
	f.Scope = records.HeldScope{}
	if err := f.Service.ForgetErased(t.Context(), erased(f.benID)); err != nil {
		t.Fatal(err)
	}
	by(uuid.UUID{})
}
