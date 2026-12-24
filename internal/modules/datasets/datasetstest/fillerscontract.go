// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasetstest

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
)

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

// A new owner has agreed to nothing, and what the last one's run left
// waiting goes; saved again, the workflow stays detached.
func holdsNewOwner(t *testing.T, s datasets.Store) {
	ctx, ada, ben, d := t.Context(), uuid.NewV7(), uuid.NewV7(), set(uuid.NewV7(), uuid.NewV7())
	insert(t, s, d)
	flow := waits(t, s, d, pending(ada, at))
	for range 2 {
		in(t, s, func(ctx context.Context, tx datasets.Store) error {
			return tx.Connect(ctx, flow, ben, []uuid.UUID{d.ID}, at)
		})
		fillers, err := s.Fillers(ctx, []uuid.UUID{d.ID})
		if err != nil || len(fillers[d.ID]) != 1 || !reflect.DeepEqual(fillers[d.ID][0], datasets.Filler{WorkflowID: flow}) {
			t.Errorf("fillers %+v %v", fillers, err)
		}
	}
}

// pending is a write of by's workflow that waits since a time.
func pending(by uuid.UUID, since time.Time) *datasets.Pending {
	return &datasets.Pending{ID: uuid.NewV7(), Rows: []datasets.Cells{{"open": 1.0}}, Count: 1, Digest: "d", Columns: "open", By: by, At: since}
}

// waits has a new workflow of p's person fill d and p wait.
func waits(t *testing.T, s datasets.Store, d datasets.DataSet, p *datasets.Pending) (flow uuid.UUID) {
	t.Helper()
	flow = uuid.NewV7()
	in(t, s, func(ctx context.Context, tx datasets.Store) error {
		if err := tx.Connect(ctx, flow, p.By, []uuid.UUID{d.ID}, at); err != nil {
			return err
		}
		return tx.SetPending(ctx, d.ID, flow, p)
	})
	return flow
}

func holdsPending(t *testing.T, s datasets.Store) {
	ctx, ada := t.Context(), uuid.NewV7()
	d := set(uuid.NewV7(), ada)
	insert(t, s, d)
	early, late := pending(ada, at), pending(ada, at.Add(time.Minute))
	many := slices.Repeat(early.Rows, datasets.PreviewRows+1)
	early.Rows, early.Count = many, len(many)
	waits(t, s, d, early)
	waits(t, s, d, late)
	page, err := s.Pending(ctx, uuid.UUID{}, time.Time{}, uuid.UUID{}, 1)
	if err != nil || len(page) != 1 || page[0].ID != early.ID || page[0].Name != d.Name || page[0].ChannelID != d.ChannelID {
		t.Fatalf("waiting: %+v %v", page, err)
	}
	if len(page[0].Rows) != datasets.PreviewRows || page[0].Count != len(many) {
		t.Errorf("the first rows: %+v", page[0])
	}
	whole, err := s.PendingByID(ctx, early.ID)
	if err != nil || !reflect.DeepEqual(whole.Rows, many) || whole.Count != len(many) {
		t.Errorf("one of them: %+v %v", whole, err)
	}
	for channel, want := range map[uuid.UUID][]uuid.UUID{d.ChannelID: {late.ID}, uuid.NewV7(): nil} {
		next, err := s.Pending(ctx, channel, early.At, early.ID, 5)
		var got []uuid.UUID
		for _, w := range next {
			got = append(got, w.ID)
		}
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("the next: %v %v, want %v", got, err, want)
		}
	}
}

func holdsDecided(t *testing.T, s datasets.Store) {
	ctx, d := t.Context(), set(uuid.NewV7(), uuid.NewV7())
	insert(t, s, d)
	early, late := pending(d.CreatedBy, at), pending(d.CreatedBy, at)
	first, second := waits(t, s, d, early), waits(t, s, d, late)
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
		for _, want := range []datasets.Filler{
			{WorkflowID: first, Accepted: "open", AcceptedID: early.ID, AcceptedDigest: "d"},
			{WorkflowID: second, Rejected: late.ID},
		} {
			got, ok, err := tx.Filler(ctx, d.ID, want.WorkflowID)
			want.AgreedBy, want.AttachedAt = got.AgreedBy, got.AttachedAt
			if err != nil || !ok || !reflect.DeepEqual(got, want) {
				t.Errorf("decided: %+v %v %v, want %+v", got, ok, err, want)
			}
		}
		return nil
	})
}

// Writes older than the retention wait no more, and count as rejected; a
// hold on their channel or on whose rights they are of keeps them.
func holdsExpired(t *testing.T, s datasets.Store) {
	ctx, ada, ben := t.Context(), uuid.NewV7(), uuid.NewV7()
	d, e := set(uuid.NewV7(), ada), set(uuid.NewV7(), ada)
	insert(t, s, d, e)
	wait := func(to datasets.DataSet, by uuid.UUID, since time.Time) uuid.UUID {
		p := pending(by, since)
		waits(t, s, to, p)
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
