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

	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
)

var at = time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)

// StoreContract is what every datasets.Store holds: this package's fake in
// its unit test and the postgres store in its integration test, so the
// fake cannot drift from the real store. open returns an empty store.
func StoreContract(t *testing.T, open func(t *testing.T) datasets.Store) {
	for name, holds := range map[string]func(*testing.T, datasets.Store){
		"a channel's data sets":          holdsSets,
		"an empty one like a new one":    holdsEmptyTwin,
		"a failed change leaves nothing": holdsRollback,
		"agreements to a source":         holdsAgreements,
		"rows in the order of writing":   holdsRows,
		"a row of the longest key":       holdsLongestKey,
		"who fills a data set":           holdsFillers,
		"a workflow's new owner":         holdsNewOwner,
		"writes that wait":               holdsPending,
		"a person's answer to a write":   holdsDecided,
		"writes that wait too long":      holdsExpired,
		"the policy by its version":      holdsPolicy,
		"a person's data":                holdsPersonal,
		"everyone named":                 holdsNamed,
		"a person's erasure":             holdsErased,
		"a person's writes that wait":    holdsPersonalWaiting,
		"rows past the retention":        holdsExpiring,
		"what holds keep":                holdsHeld,
		"a hold on what waits":           holdsHeldWaiting,
	} {
		t.Run(name, func(t *testing.T) { holds(t, open(t)) })
	}
}

func set(channelID, by uuid.UUID) datasets.DataSet {
	return datasets.DataSet{
		ID: uuid.NewV7(), ChannelID: channelID, Name: "Open tickets", Columns: []datasets.Column{{Name: "open", Type: datasets.TypeNumber}},
		Audience: datasets.AudienceChannel, Version: 1, CreatedBy: by, CreatedAt: at, UpdatedAt: at,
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
	in(t, s, func(ctx context.Context, tx datasets.Store) error { return tx.Delete(ctx, first.ID) })
	if _, err := s.DataSet(ctx, first.ID); !errors.Is(err, datasets.ErrNotFound) {
		t.Errorf("deleted: %v", err)
	}
}

func holdsEmptyTwin(t *testing.T, s datasets.Store) {
	channel, by := uuid.NewV7(), uuid.NewV7()
	d := set(channel, by)
	keyed := set(channel, by)
	keyed.Key = "open"
	insert(t, s, d, keyed)
	twin := func(change func(*datasets.DataSet)) uuid.UUID {
		t.Helper()
		like := set(channel, by)
		change(&like)
		var got datasets.DataSet
		in(t, s, func(ctx context.Context, tx datasets.Store) (err error) {
			if got, err = tx.EmptyTwin(ctx, like); errors.Is(err, datasets.ErrNotFound) {
				return nil
			}
			return err
		})
		return got.ID
	}
	for name, c := range map[string]struct {
		change func(*datasets.DataSet)
		want   uuid.UUID
	}{
		"the same":        {func(*datasets.DataSet) {}, d.ID},
		"with a key":      {func(d *datasets.DataSet) { d.Key = "open" }, keyed.ID},
		"another name":    {func(d *datasets.DataSet) { d.Name = "Tickets" }, uuid.UUID{}},
		"another creator": {func(d *datasets.DataSet) { d.CreatedBy = uuid.NewV7() }, uuid.UUID{}},
		"another channel": {func(d *datasets.DataSet) { d.ChannelID = uuid.NewV7() }, uuid.UUID{}},
		"other readers":   {func(d *datasets.DataSet) { d.Audience = datasets.AudienceOwn }, uuid.UUID{}},
		"other columns": {func(d *datasets.DataSet) {
			d.Columns = []datasets.Column{{Name: "open", Type: datasets.TypeText}}
		}, uuid.UUID{}},
	} {
		if got := twin(c.change); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
	write(t, s, row(d, by, ""))
	if got := twin(func(*datasets.DataSet) {}); got != (uuid.UUID{}) {
		t.Errorf("a filled one: %s", got)
	}
}

func holdsAgreements(t *testing.T, s datasets.Store) {
	d, by := set(uuid.NewV7(), uuid.NewV7()), uuid.NewV7()
	insert(t, s, d)
	for _, source := range []string{"old", "new"} {
		in(t, s, func(ctx context.Context, tx datasets.Store) error { return tx.Agree(ctx, d.ID, by, source, at) })
	}
	for person, want := range map[uuid.UUID]string{by: "new", uuid.NewV7(): ""} {
		agreed, err := s.Agreement(t.Context(), d.ID, person)
		if err != nil || agreed != want {
			t.Errorf("agreement %q %v, want %q", agreed, err, want)
		}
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

func holdsLongestKey(t *testing.T, s datasets.Store) {
	d := set(uuid.NewV7(), uuid.NewV7())
	insert(t, s, d)
	long := row(d, d.CreatedBy, strings.Repeat("k", datasets.MaxKeyBytes))
	write(t, s, long)
	got, err := s.RowsOfKeys(t.Context(), d.ID, []string{long.Key})
	if err != nil || !slices.Equal(rowIDs(got), []uuid.UUID{long.ID}) {
		t.Errorf("by its key: %v %v", rowIDs(got), err)
	}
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
	in(t, s, func(ctx context.Context, tx datasets.Store) error { return tx.Forget(ctx, []uuid.UUID{admin}) })
	p, err = s.Policy(ctx)
	if err != nil || p.Version != 2 || p.Limits != next.Limits || !slices.Equal(p.Tools, next.Tools) || p.UpdatedBy != (uuid.UUID{}) || !p.UpdatedAt.Equal(at) {
		t.Errorf("after, once the admin is erased: %+v %v", p, err)
	}
}
