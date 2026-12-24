// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasetstest

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
)

var at = time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)

// StoreContract is what every datasets.Store holds: this package's fake in
// its unit test and the postgres store in its integration test, so the
// fake cannot drift from the real store. open returns an empty store.
func StoreContract(t *testing.T, open func(t *testing.T) datasets.Store) {
	for name, holds := range map[string]func(*testing.T, datasets.Store){
		"a channel's data sets":          holdsSets,
		"a failed change leaves nothing": holdsRollback,
		"rows in the order of writing":   holdsRows,
		"who fills a data set":           holdsFillers,
		"writes that wait":               holdsPending,
		"writes that wait too long":      holdsExpired,
		"the policy by its version":      holdsPolicy,
		"a person's data and erasure":    holdsPersonal,
		"what holds keep":                holdsHeld,
	} {
		t.Run(name, func(t *testing.T) { holds(t, open(t)) })
	}
}

func set(channelID, by uuid.UUID) datasets.DataSet {
	return datasets.DataSet{
		ID: uuid.NewV7(), ChannelID: channelID, Name: "Open tickets", Columns: []datasets.Column{{Name: "open", Type: datasets.TypeNumber}},
		Settings: datasets.Settings{Audience: datasets.AudienceChannel}, Version: 1, CreatedBy: by, CreatedAt: at, UpdatedAt: at,
	}
}

func row(d datasets.DataSet, by uuid.UUID, key string) datasets.Row {
	return datasets.Row{ID: uuid.NewV7(), DataSetID: d.ID, Key: key, Cells: datasets.Cells{"open": 3.5, "queue": key}, By: by, WrittenAt: at}
}

// in runs fn in a transaction that must succeed.
func in(t *testing.T, s datasets.Store, fn func(context.Context, datasets.Store) error) {
	t.Helper()
	if err := s.InTx(t.Context(), fn); err != nil {
		t.Fatal(err)
	}
}

func insert(t *testing.T, s datasets.Store, sets ...datasets.DataSet) {
	t.Helper()
	in(t, s, func(ctx context.Context, tx datasets.Store) error {
		for _, d := range sets {
			if err := tx.Insert(ctx, d, 10); err != nil {
				return err
			}
		}
		return nil
	})
}

func write(t *testing.T, s datasets.Store, rows ...datasets.Row) {
	t.Helper()
	in(t, s, func(ctx context.Context, tx datasets.Store) error { return tx.InsertRows(ctx, rows) })
}

func rowIDs(rows []datasets.Row) []uuid.UUID {
	out := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		out[i] = r.ID
	}
	return out
}

func keptIDs(rows []datasets.KeptRow) []uuid.UUID {
	out := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		out[i] = r.ID
	}
	return out
}

func holdsSets(t *testing.T, s datasets.Store) {
	ctx, channel, by := t.Context(), uuid.NewV7(), uuid.NewV7()
	first, second, other := set(channel, by), set(channel, by), set(uuid.NewV7(), by)
	insert(t, s, first, second, other)
	err := s.InTx(ctx, func(ctx context.Context, tx datasets.Store) error { return tx.Insert(ctx, set(channel, by), 2) })
	if !errors.Is(err, datasets.ErrConflict) {
		t.Errorf("one more than the limit: %v", err)
	}
	page, err := s.Of(ctx, channel, uuid.UUID{}, 1)
	if err != nil || len(page) != 1 || page[0].ID != second.ID {
		t.Errorf("first page: %+v %v", page, err)
	}
	page, err = s.Of(ctx, channel, second.ID, 5)
	if err != nil || len(page) != 1 || page[0].ID != first.ID {
		t.Errorf("second page: %+v %v", page, err)
	}
	next := first
	next.Name, next.Key, next.Version, next.WidenedAt = "Tickets", "open", 2, at.Add(time.Minute)
	next.Settings = datasets.Settings{Audience: datasets.AudienceOwn, Source: &datasets.Source{Tool: "x", Arguments: map[string]any{"a": "b"}, Group: "calendar"}}
	in(t, s, func(ctx context.Context, tx datasets.Store) error {
		if _, err := tx.Lock(ctx, first.ID); err != nil {
			return err
		}
		return tx.Update(ctx, next)
	})
	got, err := s.DataSet(ctx, first.ID)
	if err != nil || got.Name != "Tickets" || got.Key != "open" || got.Version != 2 || !got.WidenedAt.Equal(next.WidenedAt) ||
		!reflect.DeepEqual(got.Source, next.Source) || !slices.Equal(got.Columns, first.Columns) || got.CreatedBy != by {
		t.Errorf("changed: %+v %v", got, err)
	}
	written := second
	written.WrittenAt, written.Minute, written.Writes = at, at, 3
	for _, mark := range []func(context.Context, datasets.Store) error{
		func(ctx context.Context, tx datasets.Store) error {
			return tx.MarkFailed(ctx, second.ID, datasets.Failure{At: at, Reason: datasets.ReasonFailed})
		},
		func(ctx context.Context, tx datasets.Store) error { return tx.MarkWritten(ctx, written) },
	} {
		in(t, s, mark)
		if got, err = s.DataSet(ctx, second.ID); err != nil {
			t.Fatal(err)
		}
		if failed := got.WrittenAt.IsZero(); failed != (got.Failure.Reason == datasets.ReasonFailed) || !failed && got.Writes != 3 {
			t.Errorf("marked: %+v", got)
		}
	}
	in(t, s, func(ctx context.Context, tx datasets.Store) error {
		if err := tx.Agree(ctx, first.ID, by, "old", at); err != nil {
			return err
		}
		return tx.Agree(ctx, first.ID, by, "new", at)
	})
	for person, want := range map[uuid.UUID]string{by: "new", uuid.NewV7(): ""} {
		agreed, err := s.Agreement(ctx, first.ID, person)
		if err != nil || agreed != want {
			t.Errorf("agreement %q %v, want %q", agreed, err, want)
		}
	}
	in(t, s, func(ctx context.Context, tx datasets.Store) error { return tx.Delete(ctx, first.ID) })
	if _, err := s.DataSet(ctx, first.ID); !errors.Is(err, datasets.ErrNotFound) {
		t.Errorf("deleted: %v", err)
	}
}

func holdsRollback(t *testing.T, s datasets.Store) {
	d, failed := set(uuid.NewV7(), uuid.NewV7()), errors.New("failed")
	err := s.InTx(t.Context(), func(ctx context.Context, tx datasets.Store) error {
		if err := tx.Insert(ctx, d, 5); err != nil {
			return err
		}
		return failed
	})
	if !errors.Is(err, failed) {
		t.Fatalf("the change: %v", err)
	}
	if _, err := s.DataSet(t.Context(), d.ID); !errors.Is(err, datasets.ErrNotFound) {
		t.Errorf("after it failed: %v", err)
	}
	if err := s.Emit(t.Context(), datasets.Event{ChannelID: d.ChannelID, DataSetID: d.ID}); err == nil {
		t.Error("an event outside a transaction")
	}
}

func holdsRows(t *testing.T, s datasets.Store) {
	ctx, ada, ben, d := t.Context(), uuid.NewV7(), uuid.NewV7(), set(uuid.NewV7(), uuid.NewV7())
	insert(t, s, d)
	a, b, c := row(d, ada, "a"), row(d, ben, "b"), row(d, ada, "")
	write(t, s, a, b, c)
	list := func(name string, got []datasets.Row, err error, want ...datasets.Row) {
		t.Helper()
		if err != nil || !slices.Equal(rowIDs(got), rowIDs(want)) {
			t.Errorf("%s: %v %v, want %v", name, rowIDs(got), err, rowIDs(want))
		}
	}
	got, err := s.Rows(ctx, d.ID, uuid.UUID{}, 2)
	list("first page", got, err, c, b)
	if len(got) == 2 && (got[1].Key != "b" || got[1].By != ben || got[1].Cells["open"] != 3.5 || !got[1].WrittenAt.Equal(at)) {
		t.Errorf("a row: %+v", got[1])
	}
	got, err = s.Rows(ctx, d.ID, b.ID, 2)
	list("second page", got, err, a)
	got, err = s.RowsOfKeys(ctx, d.ID, []string{"a", "x"})
	list("by key", got, err, a)
	got, err = s.RowsPast(ctx, d.ID, 2, 5)
	list("past two", got, err, a)
	got, err = s.RowsPast(ctx, d.ID, 0, 2)
	list("two of all", got, err, c, b)
	got, err = s.RowsNotBy(ctx, d.ID, ada, 5)
	list("not ada's", got, err, b)
	got, err = s.RowsNotBy(ctx, d.ID, uuid.UUID{}, 5)
	list("all", got, err, a, b, c)
	got, err = s.RowsNotBy(ctx, d.ID, uuid.UUID{}, 2)
	list("the first two", got, err, a, b)
	long := row(d, ada, strings.Repeat("k", datasets.MaxKeyBytes))
	write(t, s, long)
	got, err = s.RowsOfKeys(ctx, d.ID, []string{long.Key})
	list("by the longest key", got, err, long)
	in(t, s, func(ctx context.Context, tx datasets.Store) error { return tx.DeleteRows(ctx, []uuid.UUID{long.ID}) })
	if err := s.InTx(ctx, func(ctx context.Context, tx datasets.Store) error {
		return tx.InsertRows(ctx, []datasets.Row{row(d, ada, "a")})
	}); err == nil {
		t.Error("a second row of a key")
	}
	in(t, s, func(ctx context.Context, tx datasets.Store) error { return tx.DeleteRows(ctx, []uuid.UUID{a.ID}) })
	counts, err := s.CountRows(ctx, []uuid.UUID{d.ID, uuid.NewV7()})
	if err != nil || counts[d.ID] != 2 {
		t.Errorf("counted %v %v", counts, err)
	}
	for id, want := range map[uuid.UUID]bool{a.ID: false, b.ID: true} {
		has, err := s.HasRow(ctx, id)
		if err != nil || has != want {
			t.Errorf("row %s: %v %v, want %v", id, has, err, want)
		}
	}
}

func holdsFillers(t *testing.T, s datasets.Store) {
	ctx, ada, ben, flow := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	d, e := set(uuid.NewV7(), ada), set(uuid.NewV7(), ada)
	insert(t, s, d, e)
	later := at.Add(time.Hour)
	connect := func(owner uuid.UUID, when time.Time, ids ...uuid.UUID) {
		t.Helper()
		in(t, s, func(ctx context.Context, tx datasets.Store) error { return tx.Connect(ctx, flow, owner, ids, when) })
	}
	agreed := func(want uuid.UUID, since time.Time) {
		t.Helper()
		fillers, err := s.Fillers(ctx, []uuid.UUID{d.ID})
		if err != nil || len(fillers[d.ID]) != 1 || fillers[d.ID][0].WorkflowID != flow || fillers[d.ID][0].AgreedBy != want ||
			!fillers[d.ID][0].AttachedAt.Equal(since) {
			t.Errorf("fillers %+v %v, want agreed by %s since %s", fillers, err, want, since)
		}
	}
	attach := func(owner uuid.UUID, when time.Time) {
		t.Helper()
		for id, want := range map[uuid.UUID]bool{flow: true, uuid.NewV7(): false} {
			found, err := s.Attach(ctx, d.ID, id, owner, when)
			if err != nil || found != want {
				t.Errorf("attach: %v %v, want %v", found, err, want)
			}
		}
	}
	connect(ada, at, d.ID, e.ID, uuid.NewV7()) // one that is gone counts for nothing
	agreed(ada, at)
	connect(ada, later, d.ID)
	agreed(ada, at)
	in(t, s, func(ctx context.Context, tx datasets.Store) error {
		return tx.SetPending(ctx, d.ID, flow, &datasets.Pending{ID: uuid.NewV7(), Count: 1, Digest: "d", Columns: "open", By: ada, At: at})
	})
	connect(ben, later, d.ID) // a new owner has agreed to nothing
	agreed(uuid.UUID{}, time.Time{})
	fillers, err := s.Fillers(ctx, []uuid.UUID{d.ID})
	if err != nil || fillers[d.ID][0].Pending != nil {
		t.Errorf("what the last owner's run left: %+v %v", fillers, err)
	}
	attach(ada, at)
	attach(ada, later)
	agreed(ada, at)
	filled, err := s.FilledBy(ctx, flow)
	if err != nil || !slices.Equal(filled, []uuid.UUID{d.ID}) {
		t.Errorf("filled %v %v", filled, err)
	}
	in(t, s, func(ctx context.Context, tx datasets.Store) error { return tx.Detach(ctx, d.ID, ada) })
	agreed(ada, at)
	in(t, s, func(ctx context.Context, tx datasets.Store) error { return tx.Detach(ctx, d.ID, ben) })
	agreed(uuid.UUID{}, time.Time{})
	attach(ben, later)
	agreed(ben, later)
	in(t, s, func(ctx context.Context, tx datasets.Store) error { return tx.Detach(ctx, d.ID, uuid.UUID{}) })
	agreed(uuid.UUID{}, time.Time{})
}

// Writes older than the retention wait no more, and count as rejected; a hold on their channel or on whose rights they are of keeps them.
func holdsExpired(t *testing.T, s datasets.Store) {
	ctx, ada, ben := t.Context(), uuid.NewV7(), uuid.NewV7()
	d, e := set(uuid.NewV7(), ada), set(uuid.NewV7(), ada)
	insert(t, s, d, e)
	wait := func(to datasets.DataSet, by uuid.UUID, when time.Time) uuid.UUID {
		t.Helper()
		flow, p := uuid.NewV7(), &datasets.Pending{ID: uuid.NewV7(), Rows: []datasets.Cells{{"open": 1.0}}, Count: 1, Digest: "d", Columns: "open", By: by, At: when}
		in(t, s, func(ctx context.Context, tx datasets.Store) error {
			if err := tx.Connect(ctx, flow, by, []uuid.UUID{to.ID}, when); err != nil {
				return err
			}
			return tx.SetPending(ctx, to.ID, flow, p)
		})
		return p.ID
	}
	old, bens, elsewhere, young := wait(d, ada, at), wait(d, ben, at), wait(e, ada, at), wait(d, ada, at.Add(time.Hour))
	expire := func(channel uuid.UUID, held records.HeldScope, left ...uuid.UUID) {
		t.Helper()
		if _, err := s.ExpirePending(ctx, at.Add(time.Minute), channel, held); err != nil {
			t.Fatal(err)
		}
		for _, id := range []uuid.UUID{old, bens, elsewhere, young} {
			_, err := s.PendingByID(ctx, id)
			if want := slices.Contains(left, id); want && err != nil || !want && !errors.Is(err, datasets.ErrNotFound) {
				t.Errorf("%s: %v, want it left: %v", id, err, want)
			}
		}
	}
	expire(d.ChannelID, records.HeldScope{Channels: []uuid.UUID{d.ChannelID}}, old, bens, elsewhere, young)
	expire(d.ChannelID, records.HeldScope{Custodians: []uuid.UUID{ben}}, bens, elsewhere, young)
	expire(uuid.UUID{}, records.HeldScope{}, young)
	fillers, err := s.Fillers(ctx, []uuid.UUID{e.ID})
	if err != nil || len(fillers[e.ID]) != 1 || fillers[e.ID][0].Rejected != elsewhere {
		t.Errorf("once expired: %+v %v", fillers, err)
	}
}

func holdsPending(t *testing.T, s datasets.Store) {
	ctx, ada, first, second := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	d := set(uuid.NewV7(), ada)
	insert(t, s, d)
	many := slices.Repeat([]datasets.Cells{{"open": 1.0}}, datasets.PreviewRows+1)
	early := &datasets.Pending{ID: uuid.NewV7(), Rows: many, Count: len(many), Digest: "d1", Columns: "open", By: ada, At: at}
	late := &datasets.Pending{ID: uuid.NewV7(), Rows: many[:1], Count: 1, Digest: "d2", Columns: "open", By: ada, At: at.Add(time.Minute)}
	in(t, s, func(ctx context.Context, tx datasets.Store) error {
		for flow, p := range map[uuid.UUID]*datasets.Pending{first: early, second: late} {
			if err := tx.Connect(ctx, flow, ada, []uuid.UUID{d.ID}, at); err != nil {
				return err
			}
			if err := tx.SetPending(ctx, d.ID, flow, p); err != nil {
				return err
			}
		}
		return nil
	})
	page, err := s.Pending(ctx, uuid.UUID{}, time.Time{}, uuid.UUID{}, 1)
	if err != nil || len(page) != 1 || page[0].ID != early.ID || page[0].Name != d.Name || page[0].ChannelID != d.ChannelID || len(page[0].Rows) != datasets.PreviewRows || page[0].Count != len(many) {
		t.Fatalf("waiting: %+v %v", page, err)
	}
	whole, err := s.PendingByID(ctx, early.ID)
	if err != nil || !reflect.DeepEqual(whole.Rows, many) || whole.Count != len(many) {
		t.Errorf("one of them: %+v %v", whole, err)
	}
	page, err = s.Pending(ctx, d.ChannelID, page[0].At, page[0].ID, 5)
	if err != nil || len(page) != 1 || page[0].ID != late.ID {
		t.Errorf("the next: %+v %v", page, err)
	}
	page, err = s.Pending(ctx, uuid.NewV7(), time.Time{}, uuid.UUID{}, 5)
	if err != nil || len(page) != 0 {
		t.Errorf("elsewhere: %+v %v", page, err)
	}
	for id, accepted := range map[uuid.UUID]bool{early.ID: true, late.ID: false} {
		found, err := s.Decide(ctx, id, accepted)
		if err != nil || !found {
			t.Errorf("decide: %v %v", found, err)
		}
		if found, err = s.Decide(ctx, id, accepted); err != nil || found {
			t.Errorf("decide again: %v %v", found, err)
		}
		if _, err := s.PendingByID(ctx, id); !errors.Is(err, datasets.ErrNotFound) {
			t.Errorf("decided: %v", err)
		}
	}
	in(t, s, func(ctx context.Context, tx datasets.Store) error {
		a, ok, err := tx.Filler(ctx, d.ID, first)
		if err != nil || !ok || a.Accepted != "open" || a.AcceptedID != early.ID || a.AcceptedDigest != "d1" || a.Pending != nil {
			t.Errorf("accepted: %+v %v %v", a, ok, err)
		}
		b, ok, err := tx.Filler(ctx, d.ID, second)
		if err != nil || !ok || b.Accepted != "" || b.Rejected != late.ID {
			t.Errorf("rejected: %+v %v %v", b, ok, err)
		}
		return nil
	})
}

func holdsPolicy(t *testing.T, s datasets.Store) {
	ctx, admin := t.Context(), uuid.NewV7()
	p, err := s.Policy(ctx)
	if err != nil || !reflect.DeepEqual(p, datasets.DefaultPolicy()) {
		t.Errorf("before one is set: %+v %v", p, err)
	}
	next := datasets.Policy{Limits: datasets.Limits{PerChannel: 3, Rows: 40, WritesPerMinute: 5}, Tools: []string{"a", "b"}, UpdatedBy: admin, UpdatedAt: at}
	for v := range 2 {
		next.Version = v + 1
		if err := s.SetPolicy(ctx, next, v); err != nil {
			t.Fatalf("from %d: %v", v, err)
		}
		if err := s.SetPolicy(ctx, next, v); !errors.Is(err, datasets.ErrStale) {
			t.Errorf("from %d again: %v", v, err)
		}
	}
	in(t, s, func(ctx context.Context, tx datasets.Store) error { return tx.Forget(ctx, admin) })
	p, err = s.Policy(ctx)
	if err != nil || p.Version != 2 || p.Limits != next.Limits || !slices.Equal(p.Tools, next.Tools) || p.UpdatedBy != (uuid.UUID{}) || !p.UpdatedAt.Equal(at) {
		t.Errorf("after, once the admin is erased: %+v %v", p, err)
	}
}

func holdsPersonal(t *testing.T, s datasets.Store) {
	ctx, ada, ben, flow := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	mine, theirs := set(uuid.NewV7(), ada), set(uuid.NewV7(), ben)
	theirs.Audience, theirs.People = datasets.AudienceChosen, []uuid.UUID{ada, ben}
	insert(t, s, mine, theirs)
	a, b, c := row(mine, ada, ""), row(theirs, ada, ""), row(mine, ben, "")
	write(t, s, a, b, c)
	in(t, s, func(ctx context.Context, tx datasets.Store) error {
		return tx.Connect(ctx, flow, ada, []uuid.UUID{mine.ID}, at)
	})
	created, err := s.CreatedBy(ctx, ada)
	if err != nil || len(created) != 1 || created[0].ID != mine.ID {
		t.Errorf("created: %+v %v", created, err)
	}
	rows, err := s.RowsBy(ctx, ada, a.ID, 5)
	if err != nil || !slices.Equal(rowIDs(rows), []uuid.UUID{b.ID}) {
		t.Errorf("written, second page: %v %v", rowIDs(rows), err)
	}
	// eve is named by writes that wait alone.
	eve, waits := uuid.NewV7(), map[uuid.UUID]uuid.UUID{mine.ID: uuid.NewV7(), theirs.ID: uuid.NewV7()}
	in(t, s, func(ctx context.Context, tx datasets.Store) error {
		for to, id := range waits {
			other := uuid.NewV7()
			if err := tx.Connect(ctx, other, ben, []uuid.UUID{to}, at); err != nil {
				return err
			}
			if err := tx.SetPending(ctx, to, other, &datasets.Pending{ID: id, Digest: "d", Columns: "open", By: eve, At: at}); err != nil {
				return err
			}
		}
		return nil
	})
	named, err := s.NamedPeople(ctx, uuid.UUID{}, 5)
	want := slices.SortedFunc(slices.Values([]uuid.UUID{ada, ben, eve}), uuid.UUID.Compare)
	if err != nil || !slices.Equal(named, want) {
		t.Errorf("named %v %v, want %v", named, err, want)
	}
	// A hold on the other channel keeps the name on its rows.
	in(t, s, func(ctx context.Context, tx datasets.Store) error {
		if err := tx.Forget(ctx, ada); err != nil {
			return err
		}
		if err := tx.Forget(ctx, eve); err != nil {
			return err
		}
		return tx.ForgetWriters(ctx, []uuid.UUID{ada, eve}, []uuid.UUID{theirs.ChannelID})
	})
	for to, by := range map[uuid.UUID]uuid.UUID{mine.ID: {}, theirs.ID: eve} {
		w, err := s.PendingByID(ctx, waits[to])
		if err != nil || w.By != by {
			t.Errorf("waiting once erased: by %s %v, want %s", w.By, err, by)
		}
	}
	left, err := s.DataSet(ctx, theirs.ID)
	if err != nil || !slices.Equal(left.People, []uuid.UUID{ben}) || left.Audience != datasets.AudienceChosen {
		t.Errorf("its readers: %+v %v", left, err)
	}
	rows, err = s.RowsBy(ctx, ada, uuid.UUID{}, 5)
	if err != nil || !slices.Equal(rowIDs(rows), []uuid.UUID{b.ID}) {
		t.Errorf("held: %v %v", rowIDs(rows), err)
	}
	created, err = s.CreatedBy(ctx, ada)
	if err != nil || len(created) != 0 {
		t.Errorf("created once erased: %+v %v", created, err)
	}
	fillers, err := s.Fillers(ctx, []uuid.UUID{mine.ID})
	if err != nil || slices.ContainsFunc(fillers[mine.ID], func(f datasets.Filler) bool { return f.AgreedBy == ada }) {
		t.Errorf("fillers once erased: %+v %v", fillers, err)
	}
	expiring, err := s.Expiring(ctx, at.Add(time.Second), mine.ChannelID, uuid.UUID{}, 5)
	if err != nil || !slices.Equal(keptIDs(expiring), []uuid.UUID{a.ID, c.ID}) || expiring[0].ChannelID != mine.ChannelID || expiring[0].Name != mine.Name {
		t.Errorf("expiring in one channel: %+v %v", expiring, err)
	}
	expiring, err = s.Expiring(ctx, at.Add(time.Second), uuid.UUID{}, a.ID, 1)
	if err != nil || !slices.Equal(keptIDs(expiring), []uuid.UUID{b.ID}) {
		t.Errorf("expiring anywhere: %v %v", keptIDs(expiring), err)
	}
	expiring, err = s.Expiring(ctx, at, uuid.UUID{}, uuid.UUID{}, 5)
	if err != nil || len(expiring) != 0 {
		t.Errorf("not yet: %v %v", keptIDs(expiring), err)
	}
}

func holdsHeld(t *testing.T, s datasets.Store) {
	ctx, ada, ben := t.Context(), uuid.NewV7(), uuid.NewV7()
	d := set(uuid.NewV7(), ada)
	insert(t, s, d)
	there, gone := row(d, ada, ""), row(d, ben, "")
	write(t, s, there)
	kept := datasets.KeptRow{Row: gone, ChannelID: d.ChannelID, Name: d.Name, RemovedAt: at.Add(time.Hour)}
	in(t, s, func(ctx context.Context, tx datasets.Store) error { return tx.Keep(ctx, []datasets.KeptRow{kept}) })
	for name, c := range map[string]struct {
		q    datasets.HeldQuery
		want []uuid.UUID
	}{
		"the channel":  {datasets.HeldQuery{WholeChannel: true}, []uuid.UUID{there.ID, gone.ID}},
		"a custodian":  {datasets.HeldQuery{People: []uuid.UUID{ben}}, []uuid.UUID{gone.ID}},
		"later":        {datasets.HeldQuery{WholeChannel: true, From: at.Add(time.Second)}, nil},
		"before":       {datasets.HeldQuery{WholeChannel: true, To: at}, nil},
		"at that time": {datasets.HeldQuery{WholeChannel: true, From: at, To: at.Add(time.Second)}, []uuid.UUID{there.ID, gone.ID}},
	} {
		c.q.ChannelID = d.ChannelID
		got, err := s.HeldRows(ctx, c.q, uuid.UUID{}, 5)
		if err != nil || !slices.Equal(keptIDs(got), c.want) {
			t.Errorf("%s: %v %v, want %v", name, keptIDs(got), err, c.want)
		}
	}
	got, err := s.HeldRows(ctx, datasets.HeldQuery{ChannelID: d.ChannelID, WholeChannel: true}, there.ID, 5)
	if err != nil || len(got) != 1 || !got[0].RemovedAt.Equal(kept.RemovedAt) || got[0].Name != d.Name {
		t.Errorf("the kept one: %+v %v", got, err)
	}
	for _, scope := range []records.HeldScope{{Channels: []uuid.UUID{d.ChannelID}}, {Custodians: []uuid.UUID{ben}}} {
		channels, err := s.HeldChannels(ctx, scope)
		if err != nil || !slices.Equal(channels, []uuid.UUID{d.ChannelID}) {
			t.Errorf("channels %v %v", channels, err)
		}
		in(t, s, func(ctx context.Context, tx datasets.Store) error { return tx.ReleaseKept(ctx, scope) })
	}
	in(t, s, func(ctx context.Context, tx datasets.Store) error {
		return tx.ReleaseKept(ctx, records.HeldScope{Custodians: []uuid.UUID{ada}})
	})
	got, err = s.HeldRows(ctx, datasets.HeldQuery{ChannelID: d.ChannelID, WholeChannel: true}, uuid.UUID{}, 5)
	if err != nil || !slices.Equal(keptIDs(got), []uuid.UUID{there.ID}) {
		t.Errorf("once released: %v %v", keptIDs(got), err)
	}
}
