// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasetstest

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
)

func holdsPersonal(t *testing.T, s datasets.Store) {
	ctx, ada, ben := t.Context(), uuid.NewV7(), uuid.NewV7()
	mine, theirs := set(uuid.NewV7(), ada), set(uuid.NewV7(), ben)
	insert(t, s, mine, theirs)
	a, b, c := row(mine, ada, ""), row(theirs, ada, ""), row(mine, ben, "")
	write(t, s, a, b, c)
	created, err := s.CreatedBy(ctx, ada)
	if err != nil || len(created) != 1 || created[0].ID != mine.ID {
		t.Errorf("created: %+v %v", created, err)
	}
	rows, err := s.RowsBy(ctx, ada, a.ID, 5)
	if err != nil || !slices.Equal(rowIDs(rows), []uuid.UUID{b.ID}) {
		t.Errorf("written, second page: %v %v", rowIDs(rows), err)
	}
	named, err := s.NamedPeople(ctx, uuid.UUID{}, 5)
	want := slices.SortedFunc(slices.Values([]uuid.UUID{ada, ben}), uuid.UUID.Compare)
	if err != nil || !slices.Equal(named, want) {
		t.Errorf("named %v %v, want %v", named, err, want)
	}
}

// NamedPeople lists everyone the tables name, and Forget, for several at
// once, leaves the writers alone.
func holdsNamed(t *testing.T, s datasets.Store) {
	ctx, stays := t.Context(), uuid.NewV7()
	creator, reader, agrees, fills, admin, writes := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	d := set(uuid.NewV7(), creator)
	d.Audience, d.People = datasets.AudienceChosen, []uuid.UUID{reader, stays, agrees}
	insert(t, s, d)
	write(t, s, row(d, writes, ""))
	in(t, s, func(ctx context.Context, tx datasets.Store) error { return tx.Agree(ctx, d.ID, agrees, "a", at) })
	in(t, s, func(ctx context.Context, tx datasets.Store) error {
		return tx.Connect(ctx, uuid.NewV7(), fills, []uuid.UUID{d.ID}, at)
	})
	if err := s.SetPolicy(ctx, datasets.Policy{Version: 1, Tools: []string{"a"}, UpdatedBy: admin, UpdatedAt: at}, 0); err != nil {
		t.Fatal(err)
	}
	named := func(want ...uuid.UUID) {
		t.Helper()
		slices.SortFunc(want, uuid.UUID.Compare)
		got, err := s.NamedPeople(ctx, uuid.UUID{}, 10)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("named %v %v, want %v", got, err, want)
		}
	}
	named(creator, reader, agrees, fills, admin, writes, stays)
	in(t, s, func(ctx context.Context, tx datasets.Store) error {
		return tx.Forget(ctx, []uuid.UUID{creator, reader, agrees, fills, admin, writes})
	})
	named(writes, stays)
}

// A person's name goes everywhere, except from the rows a hold on their
// channel keeps.
func holdsErased(t *testing.T, s datasets.Store) {
	ctx, ada, ben := t.Context(), uuid.NewV7(), uuid.NewV7()
	mine, theirs := set(uuid.NewV7(), ada), set(uuid.NewV7(), ben)
	theirs.Audience, theirs.People = datasets.AudienceChosen, []uuid.UUID{ada, ben}
	insert(t, s, mine, theirs)
	kept := row(theirs, ada, "")
	write(t, s, row(mine, ada, ""), kept)
	in(t, s, func(ctx context.Context, tx datasets.Store) error {
		return tx.Connect(ctx, uuid.NewV7(), ada, []uuid.UUID{mine.ID}, at)
	})
	in(t, s, func(ctx context.Context, tx datasets.Store) error {
		if err := tx.Forget(ctx, []uuid.UUID{ada}); err != nil {
			return err
		}
		return tx.ForgetWriters(ctx, []uuid.UUID{ada}, []uuid.UUID{theirs.ChannelID})
	})
	left, err := s.DataSet(ctx, theirs.ID)
	if err != nil || !slices.Equal(left.People, []uuid.UUID{ben}) || left.Audience != datasets.AudienceChosen {
		t.Errorf("its readers: %+v %v", left, err)
	}
	rows, err := s.RowsBy(ctx, ada, uuid.UUID{}, 5)
	if err != nil || !slices.Equal(rowIDs(rows), []uuid.UUID{kept.ID}) {
		t.Errorf("held: %v %v", rowIDs(rows), err)
	}
	created, err := s.CreatedBy(ctx, ada)
	if err != nil || len(created) != 0 {
		t.Errorf("created once erased: %+v %v", created, err)
	}
	fillers, err := s.Fillers(ctx, []uuid.UUID{mine.ID})
	if err != nil || len(fillers[mine.ID]) != 1 || slices.ContainsFunc(fillers[mine.ID], func(f datasets.Filler) bool { return f.AgreedBy == ada }) {
		t.Errorf("fillers once erased: %+v %v", fillers, err)
	}
}

// A person is named by a write that waits, and forgotten there as on a
// row: a hold on its channel keeps the name.
func holdsPersonalWaiting(t *testing.T, s datasets.Store) {
	ctx, eve, d, held := t.Context(), uuid.NewV7(), set(uuid.NewV7(), uuid.UUID{}), set(uuid.NewV7(), uuid.UUID{})
	insert(t, s, d, held)
	free, kept := pending(eve, at), pending(eve, at)
	waits(t, s, d, free)
	waits(t, s, held, kept)
	named, err := s.NamedPeople(ctx, uuid.UUID{}, 5)
	if err != nil || !slices.Equal(named, []uuid.UUID{eve}) {
		t.Errorf("named %v %v", named, err)
	}
	in(t, s, func(ctx context.Context, tx datasets.Store) error {
		if err := tx.Forget(ctx, []uuid.UUID{eve}); err != nil {
			return err
		}
		return tx.ForgetWriters(ctx, []uuid.UUID{eve}, []uuid.UUID{held.ChannelID})
	})
	for id, by := range map[uuid.UUID]uuid.UUID{free.ID: {}, kept.ID: eve} {
		w, err := s.PendingByID(ctx, id)
		if err != nil || w.By != by {
			t.Errorf("once erased: by %s %v, want %s", w.By, err, by)
		}
	}
}

func holdsExpiring(t *testing.T, s datasets.Store) {
	ctx, mine, theirs := t.Context(), set(uuid.NewV7(), uuid.NewV7()), set(uuid.NewV7(), uuid.NewV7())
	insert(t, s, mine, theirs)
	a, b, c := row(mine, mine.CreatedBy, ""), row(theirs, mine.CreatedBy, ""), row(mine, theirs.CreatedBy, "")
	write(t, s, a, b, c)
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

// A hold covers a write that waits, by its channel and by whose rights it
// has: one item, without its rows.
func holdsHeldWaiting(t *testing.T, s datasets.Store) {
	ctx, ada, ben := t.Context(), uuid.NewV7(), uuid.NewV7()
	d := set(uuid.NewV7(), ada)
	insert(t, s, d)
	p := pending(ben, at)
	flow := waits(t, s, d, p)
	want := datasets.KeptRow{ID: p.ID, DataSetID: d.ID, By: ben, WorkflowID: flow, WrittenAt: at, ChannelID: d.ChannelID, Name: d.Name, Waits: true}
	for name, c := range map[string]struct {
		q     datasets.HeldQuery
		after uuid.UUID
		found bool
	}{
		"the channel":    {datasets.HeldQuery{WholeChannel: true}, uuid.UUID{}, true},
		"a custodian":    {datasets.HeldQuery{People: []uuid.UUID{ben}}, uuid.UUID{}, true},
		"someone else":   {datasets.HeldQuery{People: []uuid.UUID{ada}}, uuid.UUID{}, false},
		"before":         {datasets.HeldQuery{WholeChannel: true, To: at}, uuid.UUID{}, false},
		"the next items": {datasets.HeldQuery{WholeChannel: true}, p.ID, false},
	} {
		c.q.ChannelID = d.ChannelID
		got, err := s.HeldRows(ctx, c.q, c.after, 5)
		if err != nil || len(got) > 0 != c.found {
			t.Errorf("%s: %+v %v", name, got, err)
			continue
		}
		if c.found {
			got[0].WrittenAt = got[0].WrittenAt.UTC()
			if !reflect.DeepEqual(got, []datasets.KeptRow{want}) {
				t.Errorf("%s: %+v, want %+v", name, got, want)
			}
		}
	}
	for _, scope := range []records.HeldScope{{Channels: []uuid.UUID{d.ChannelID}}, {Custodians: []uuid.UUID{ben}}} {
		channels, err := s.HeldChannels(ctx, scope)
		if err != nil || !slices.Equal(channels, []uuid.UUID{d.ChannelID}) {
			t.Errorf("channels %v %v", channels, err)
		}
	}
}
