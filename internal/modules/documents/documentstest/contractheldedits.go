// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documentstest

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

// keepsHeldEdits holds that an edit removed while a legal hold covers its
// document is there for the hold alone, until it is pruned.
func keepsHeldEdits(t *testing.T, s documents.Store) {
	h := editsHeld{t: t, s: s, d: document(uuid.NewV7(), uuid.NewV7())}
	if err := insert(t.Context(), t, s, h.d, 5); err != nil {
		t.Fatal(err)
	}
	undone, trimmed, waiting := h.edit(false, time.Second), h.edit(false, 0), h.edit(true, 2*time.Second)
	h.insert(undone, trimmed, waiting)
	if n := h.remove(true, undone.ID, waiting.ID); n != 2 {
		t.Errorf("%d removed, want 2", n)
	}
	h.trim(0, 1<<20, true)
	if n := h.remove(true, undone.ID); n != 0 {
		t.Errorf("%d removed again, want none", n)
	}
	h.stored()
	h.unseen(waiting)
	h.unseen(undone)
	for _, e := range []*documents.Edit{&undone, &trimmed, &waiting} {
		e.Removed = true
	}
	h.exported(undone, trimmed, waiting)

	h.keptFor(undone.For)
	v := versioned{t, s, h.d.ID}
	if !v.prunable(documents.Cut{}) {
		t.Error("what a hold left is not prunable")
	}
	// Its id is free again, and the kept one goes on under another.
	again := h.edit(false, 3*time.Second)
	again.ID = undone.ID
	h.insert(again)
	h.stored(again)
	all, err := s.EditsAfter(t.Context(), h.d.ID, uuid.UUID{}, 5)
	if err != nil || len(all) != 4 || !slices.ContainsFunc(all, func(e documents.Edit) bool { return e.Removed && e.For == undone.For }) {
		t.Errorf("with the same id again: %+v %v", all, err)
	}
	v.prune(documents.Cut{})
	h.exported(again)
	if v.prunable(documents.Cut{}) {
		t.Error("still prunable")
	}
}

// unseen holds that nobody finds or decides e, a removed one.
func (h editsHeld) unseen(e documents.Edit) {
	h.t.Helper()
	ctx := h.t.Context()
	if _, err := h.s.Edit(ctx, e.ID); !errors.Is(err, documents.ErrNotFound) {
		h.t.Errorf("found: %v", err)
	}
	for name, decide := range map[string]func(ctx context.Context, tx documents.Store) error{
		"accepted": func(ctx context.Context, tx documents.Store) error { return tx.AcceptEdit(ctx, e) },
		"rejected": func(ctx context.Context, tx documents.Store) error { return tx.RejectEdit(ctx, e.ID, false) },
	} {
		if err := h.s.InTx(ctx, decide); !errors.Is(err, documents.ErrNotFound) {
			h.t.Errorf("%s: %v", name, err)
		}
	}
	n, bytes, err := h.s.SuggestedIn(ctx, h.d.ID)
	waiting, waitingErr := h.s.Suggestions(ctx, []uuid.UUID{h.d.ChannelID}, time.Time{}, uuid.UUID{}, 5)
	theirs, theirsErr := h.s.EditsBy(ctx, e.For, uuid.UUID{}, 5)
	if err := errors.Join(err, waitingErr, theirsErr); err != nil || n != 0 || bytes != 0 || len(waiting) != 0 || len(theirs) != 0 {
		h.t.Errorf("listed: %d of %d bytes, %+v, %+v, %v", n, bytes, waiting, theirs, err)
	}
}

func (h editsHeld) exported(want ...documents.Edit) {
	h.t.Helper()
	h.listed("exported", func(after uuid.UUID, limit int) ([]documents.Edit, error) {
		return h.s.EditsAfter(h.t.Context(), h.d.ID, after, limit)
	}, want...)
}

// keptFor holds that the document names person.
func (h editsHeld) keptFor(person uuid.UUID) {
	h.t.Helper()
	people := []uuid.UUID{person}
	among, err := h.s.Naming(h.t.Context(), people, []uuid.UUID{h.d.ID})
	held, heldErr := h.s.HeldChannels(h.t.Context(), nil, people, time.Time{}, time.Time{})
	if err := errors.Join(err, heldErr); err != nil || len(among) != 1 || len(held) != 1 {
		h.t.Errorf("names %s: %v %v %v", person, among, held, err)
	}
}

// clearsRejectedText holds that the text a legal hold kept of a rejected
// suggestion goes without a retention period.
func clearsRejectedText(t *testing.T, s documents.Store) {
	h := editsHeld{t: t, s: s, d: document(uuid.NewV7(), uuid.NewV7())}
	if err := insert(t.Context(), t, s, h.d, 5); err != nil {
		t.Fatal(err)
	}
	e, v := h.edit(true, 0), versioned{t, s, h.d.ID}
	h.insert(e)
	if v.prunable(documents.Cut{}) {
		t.Error("a suggestion that waits is prunable")
	}
	h.within(func(ctx context.Context, tx documents.Store) error { return tx.RejectEdit(ctx, e.ID, true) })
	if !v.prunable(documents.Cut{}) {
		t.Error("the text of a rejected one is not prunable")
	}
	v.prune(documents.Cut{})
	e.Suggested, e.Rejected, e.Text, e.Places = false, true, jsontext.Value("[]"), []documents.Range{}
	h.exported(e)
	if v.prunable(documents.Cut{}) {
		t.Error("still prunable")
	}
}

// datesEdits holds that a hold's time has a document automation edited or
// suggested to in it, which changes no updated_at.
func datesEdits(t *testing.T, s documents.Store) {
	h := editsHeld{t: t, s: s, d: document(uuid.NewV7(), uuid.NewV7())}
	if err := insert(t.Context(), t, s, h.d, 5); err != nil {
		t.Fatal(err)
	}
	if at, err := s.LastEdit(t.Context(), h.d.ID); err != nil || !at.IsZero() {
		t.Errorf("without an edit the last is of %v, %v", at, err)
	}
	last := h.edit(true, 48*time.Hour)
	h.insert(last, h.edit(false, 0))
	if at, err := s.LastEdit(t.Context(), h.d.ID); err != nil || !at.Equal(last.At) {
		t.Errorf("the last edit is of %v, %v, want %v", at, err, last.At)
	}
	for _, c := range []struct {
		from time.Time
		want int
	}{{last.At, 1}, {last.At.Add(time.Minute), 0}} {
		got, err := s.HeldChannels(t.Context(), []uuid.UUID{h.d.ChannelID}, nil, c.from, time.Time{})
		if err != nil || len(got) != c.want {
			t.Errorf("held from %v: %v %v, want %d", c.from, got, err, c.want)
		}
	}
}
