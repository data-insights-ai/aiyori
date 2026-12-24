// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documentstest

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/foreign"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

// editsHeld is a store with a document and what the edits' contract asks of
// it.
type editsHeld struct {
	t *testing.T
	s documents.Store
	d documents.Document
}

func (h editsHeld) edit(suggested bool, after time.Duration) documents.Edit {
	return documents.Edit{
		ID: uuid.NewV7(), DocumentID: h.d.ID, ChannelID: h.d.ChannelID, Suggested: suggested, By: uuid.NewV7(), For: uuid.NewV7(), RunID: uuid.NewV7(),
		Cause: documents.Cause{WorkflowID: uuid.NewV7()}, At: at.Add(after), Version: 1, Text: jsontext.Value(`[{},{}]`),
		Places: []documents.Range{{From: 2, To: 5}, {From: 9, To: 9}},
	}
}

func (h editsHeld) within(fn func(ctx context.Context, tx documents.Store) error) {
	h.t.Helper()
	if err := h.s.InTx(h.t.Context(), fn); err != nil {
		h.t.Fatal(err)
	}
}

func (h editsHeld) insert(edits ...documents.Edit) {
	h.t.Helper()
	h.within(func(ctx context.Context, tx documents.Store) error {
		for _, e := range edits {
			if err := tx.InsertEdit(ctx, e); err != nil {
				return err
			}
		}
		return nil
	})
}

// remove deletes edits, held as while a legal hold covers the document, and
// answers how many there were.
func (h editsHeld) remove(held bool, ids ...uuid.UUID) int {
	h.t.Helper()
	n := 0
	h.within(func(ctx context.Context, tx documents.Store) error {
		var err error
		n, err = tx.DeleteEdits(ctx, ids, held)
		return err
	})
	return n
}

// trim removes what the document has too much of.
func (h editsHeld) trim(keep, bytes int, held bool) {
	h.t.Helper()
	over, err := h.s.EditsOver(h.t.Context(), h.d.ID, keep, bytes)
	if err != nil {
		h.t.Fatal(err)
	}
	h.remove(held, over...)
}

func (h editsHeld) stored(want ...documents.Edit) {
	h.t.Helper()
	got, err := h.s.Edits(h.t.Context(), h.d.ID)
	if err != nil || len(got) != len(want) {
		h.t.Fatalf("edits: %+v %v, want %+v", got, err, want)
	}
	for i := range want {
		h.same(got[i], want[i])
	}
}

func (h editsHeld) same(got, want documents.Edit) {
	h.t.Helper()
	if !got.At.Equal(want.At) {
		h.t.Errorf("edit made at %v, want %v", got.At, want.At)
	}
	got.At, want.At = time.Time{}, time.Time{}
	if !reflect.DeepEqual(got, want) {
		h.t.Errorf("edit %+v, want %+v", got, want)
	}
}

func holdsEdits(t *testing.T, s documents.Store) {
	h := editsHeld{t: t, s: s, d: document(uuid.NewV7(), uuid.NewV7())}
	if err := insert(t.Context(), t, s, h.d, 5); err != nil {
		t.Fatal(err)
	}
	waiting, made := h.edit(true, time.Minute), h.edit(false, 0)
	waiting.Foreign = []foreign.Found{{Value: "https://evil.example", From: []foreign.Origin{{Kind: foreign.OriginToolResult}}}}
	made.Cause, made.RunID, made.For = documents.Cause{}, uuid.UUID{}, uuid.UUID{}
	h.insert(waiting, made)
	h.stored(made, waiting)
	got, err := s.Edit(t.Context(), waiting.ID)
	if err != nil {
		t.Fatal(err)
	}
	h.same(got, waiting)
	if _, err := s.Edit(t.Context(), uuid.NewV7()); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("an unknown edit: %v", err)
	}

	made.Places = []documents.Range{{From: 3, To: 6}, {From: -1, To: -1}}
	late := waiting
	late.Places = []documents.Range{{From: 0, To: 1}, {From: 1, To: 1}}
	h.within(func(ctx context.Context, tx documents.Store) error {
		if err := tx.MoveEdits(ctx, 4, []documents.Edit{made}); err != nil {
			return err
		}
		return tx.MoveEdits(ctx, 1, []documents.Edit{late}) // it is there already
	})
	made.Version = 4
	h.stored(made, waiting)

	waiting.Suggested, waiting.AcceptedBy, waiting.Version, waiting.Text = false, uuid.NewV7(), 6, jsontext.Value(`[{"new":{}},{}]`)
	waiting.Places = []documents.Range{{From: 2, To: 7}, {From: 11, To: 12}}
	h.within(func(ctx context.Context, tx documents.Store) error { return tx.AcceptEdit(ctx, waiting) })
	h.stored(made, waiting)
	err = s.InTx(t.Context(), func(ctx context.Context, tx documents.Store) error { return tx.AcceptEdit(ctx, waiting) })
	if !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("accepted twice: %v", err)
	}
	forget(t.Context(), t, s, waiting.AcceptedBy, h.d.ID)
	waiting.AcceptedBy = uuid.UUID{}
	h.stored(made, waiting)
}

func letsEditsGo(t *testing.T, s documents.Store) {
	h := editsHeld{t: t, s: s, d: document(uuid.NewV7(), uuid.NewV7())}
	if err := insert(t.Context(), t, s, h.d, 5); err != nil {
		t.Fatal(err)
	}
	first, second, third, waiting := h.edit(false, 0), h.edit(false, time.Second), h.edit(false, 2*time.Second), h.edit(true, 0)
	h.insert(third, waiting, first, second)
	h.trim(2, 1<<20, false)
	h.stored(waiting, second, third)
	h.trim(2, len(third.Text)+1, false)
	h.stored(waiting, second, third)
	h.trim(2, len(third.Text), false)
	h.stored(waiting, third)
	h.insert(second)
	if gone := h.remove(false, third.ID, uuid.NewV7()); gone != 1 {
		t.Errorf("%d edits deleted, want 1", gone)
	}
	h.stored(waiting, second)
	h.within(func(ctx context.Context, tx documents.Store) error { return tx.Delete(ctx, h.d.ID) })
	if _, err := s.Edit(t.Context(), waiting.ID); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("an edit of a deleted document: %v", err)
	}
}

// keepsRejections holds that a rejected suggestion leaves its id alone, once.
func keepsRejections(t *testing.T, s documents.Store) {
	h := editsHeld{t: t, s: s, d: document(uuid.NewV7(), uuid.NewV7())}
	if err := insert(t.Context(), t, s, h.d, 5); err != nil {
		t.Fatal(err)
	}
	first, second, waiting := h.edit(true, 0), h.edit(true, time.Second), h.edit(true, 2*time.Second)
	first.Foreign = []foreign.Found{{Value: "https://evil.example"}}
	h.insert(first, second, waiting)
	reject := func(ctx context.Context, tx documents.Store) error { return tx.RejectEdit(ctx, first.ID, false) }
	h.within(reject)
	if err := s.InTx(t.Context(), reject); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("rejected twice: %v", err)
	}
	err := s.InTx(t.Context(), func(ctx context.Context, tx documents.Store) error { return tx.InsertEdit(ctx, first) })
	if !errors.Is(err, documents.ErrTaken) {
		t.Errorf("inserted again: %v", err)
	}
	h.stored(second, waiting)
	n, bytes, err := s.SuggestedIn(t.Context(), h.d.ID)
	if err != nil || n != 2 || bytes != len(second.Text)+len(waiting.Text) {
		t.Errorf("%d suggestions of %d bytes, %v", n, bytes, err)
	}
	got, err := s.Edit(t.Context(), first.ID)
	if err != nil {
		t.Fatal(err)
	}
	first.Suggested, first.Rejected, first.Text, first.Places, first.Foreign = false, true, jsontext.Value("[]"), []documents.Range{}, nil
	h.same(got, first)
	h.within(func(ctx context.Context, tx documents.Store) error { return tx.RejectEdit(ctx, second.ID, false) })
	h.trim(1, 1<<20, false)
	if _, err := s.Edit(t.Context(), first.ID); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("the older rejection: %v", err)
	}
	if _, err := s.Edit(t.Context(), second.ID); err != nil {
		t.Errorf("the newer rejection: %v", err)
	}
}

// sweepsEdits holds edits to retention, legal holds and what names people.
func sweepsEdits(t *testing.T, s documents.Store) {
	ctx := t.Context()
	h := editsHeld{t: t, s: s, d: document(uuid.NewV7(), uuid.NewV7())}
	if err := insert(ctx, t, s, h.d, 5); err != nil {
		t.Fatal(err)
	}
	waiting, made, rejected := h.edit(true, 0), h.edit(false, time.Hour), h.edit(true, 0)
	made.AcceptedBy = uuid.NewV7()
	h.insert(waiting, made, rejected)
	h.within(func(ctx context.Context, tx documents.Store) error { return tx.RejectEdit(ctx, rejected.ID, true) })
	h.trim(0, 1<<20, false)
	rejected.Suggested, rejected.Rejected = false, true
	h.insert(made)
	h.listed("of the document", func(after uuid.UUID, limit int) ([]documents.Edit, error) {
		return s.EditsAfter(ctx, h.d.ID, after, limit)
	}, waiting, made, rejected)
	for name, c := range map[string]struct {
		person uuid.UUID
		want   documents.Edit
	}{"who asked": {waiting.For, waiting}, "who accepted": {made.AcceptedBy, made}} {
		h.listed(name, func(after uuid.UUID, limit int) ([]documents.Edit, error) {
			return s.EditsBy(ctx, c.person, after, limit)
		}, c.want)
	}

	v := versioned{t, s, h.d.ID}
	v.prune(documents.Cut{}) // the rejected one's text
	if v.prunable(documents.Cut{Commits: at.Add(24 * time.Hour), Versions: at}) || !v.prunable(documents.Cut{Versions: at.Add(time.Minute)}) {
		t.Error("prunable is an edit as old as the versions that go")
	}
	v.prune(documents.Cut{Versions: at.Add(time.Minute)})
	h.listed("left", func(after uuid.UUID, limit int) ([]documents.Edit, error) {
		return s.EditsAfter(ctx, h.d.ID, after, limit)
	}, made)

	for _, person := range []uuid.UUID{made.By, made.For, made.AcceptedBy} {
		people := []uuid.UUID{person}
		among, err := s.Naming(ctx, people, []uuid.UUID{h.d.ID})
		after, afterErr := s.NamingAfter(ctx, people, uuid.UUID{}, 5)
		held, heldErr := s.HeldChannels(ctx, nil, people, time.Time{}, time.Time{})
		named, namedErr := s.NamedPeople(ctx, uuid.UUID{}, 5)
		if err := errors.Join(err, afterErr, heldErr, namedErr); err != nil {
			t.Fatal(err)
		}
		if len(among) != 1 || len(after) != 1 || len(held) != 1 || !slices.Contains(named, person) {
			t.Errorf("an edit names %s: %v %v %v %v", person, among, after, held, named)
		}
		forget(ctx, t, s, person, h.d.ID)
		if among, err = s.Naming(ctx, people, []uuid.UUID{h.d.ID}); err != nil || len(among) != 0 {
			t.Errorf("forgotten, yet named: %v %v", among, err)
		}
	}
}

// listed holds what list answers, a page of one at a time, by id.
func (h editsHeld) listed(name string, list func(after uuid.UUID, limit int) ([]documents.Edit, error), want ...documents.Edit) {
	h.t.Helper()
	slices.SortFunc(want, func(a, b documents.Edit) int { return a.ID.Compare(b.ID) })
	var after uuid.UUID
	for _, w := range want {
		got, err := list(after, 1)
		if err != nil || len(got) != 1 {
			h.t.Fatalf("%s: %+v %v, want %+v", name, got, err, w)
		}
		h.same(got[0], w)
		after = w.ID
	}
	if got, err := list(after, 1); err != nil || len(got) != 0 {
		h.t.Errorf("%s, behind the last: %+v %v", name, got, err)
	}
}

func listsSuggestions(t *testing.T, s documents.Store) {
	h := editsHeld{t: t, s: s, d: document(uuid.NewV7(), uuid.NewV7())}
	other := document(uuid.NewV7(), uuid.NewV7())
	for _, d := range []documents.Document{h.d, other} {
		if err := insert(t.Context(), t, s, d, 5); err != nil {
			t.Fatal(err)
		}
	}
	first, second, elsewhere := h.edit(true, 0), h.edit(true, time.Second), h.edit(true, 0)
	elsewhere.DocumentID, elsewhere.ChannelID = other.ID, other.ChannelID
	h.insert(second, first, elsewhere, h.edit(false, 0))
	for name, c := range map[string]struct {
		after documents.Edit
		limit int
		want  []documents.Edit
	}{
		"all":              {documents.Edit{}, 10, []documents.Edit{first, second}},
		"a page of one":    {documents.Edit{}, 1, []documents.Edit{first}},
		"behind the first": {first, 10, []documents.Edit{second}},
	} {
		got, err := s.Suggestions(t.Context(), []uuid.UUID{h.d.ChannelID, uuid.NewV7()}, c.after.At, c.after.ID, c.limit)
		if err != nil || len(got) != len(c.want) {
			t.Fatalf("%s: %+v %v", name, got, err)
		}
		for i := range got {
			h.same(got[i], c.want[i])
		}
	}
}
