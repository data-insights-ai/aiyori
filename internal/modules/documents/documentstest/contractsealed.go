// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documentstest

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

// sealedDoc is a sealed document whose entries the contract orders.
type sealedDoc struct {
	t   *testing.T
	s   documents.Store
	id  uuid.UUID
	ada uuid.UUID
}

func newSealedDoc(t *testing.T, s documents.Store) sealedDoc {
	t.Helper()
	f := sealedDoc{t: t, s: s, id: uuid.NewV7(), ada: uuid.NewV7()}
	d := document(uuid.NewV7(), f.ada)
	d.ID = f.id
	f.in(func(ctx context.Context, tx documents.Store) error {
		if err := tx.Insert(ctx, d, state("empty"), 5); err != nil {
			return err
		}
		return tx.InsertSealed(ctx, f.entry(documents.EntrySnapshot, 1, f.ada, 0), 1)
	})
	return f
}

func (f sealedDoc) in(fn func(context.Context, documents.Store) error) {
	f.t.Helper()
	if err := f.s.InTx(f.t.Context(), fn); err != nil {
		f.t.Fatal(err)
	}
}

func (f sealedDoc) entry(kind documents.EntryKind, version int, by uuid.UUID, after time.Duration) documents.Entry {
	return documents.Entry{
		DocumentID: f.id, Version: version, Kind: kind, Ref: uuid.NewV7(), Sealed: strings.Repeat("s", 100), By: by, At: at.Add(after),
	}
}

func (f sealedDoc) append(kind documents.EntryKind, version int, after time.Duration, epoch int64) (documents.Entry, bool) {
	f.t.Helper()
	e, stored := f.entry(kind, version, f.ada, after), false
	f.in(func(ctx context.Context, tx documents.Store) error {
		var err error
		stored, err = tx.AppendSealed(ctx, e, epoch)
		return err
	})
	return e, stored
}

// first is the version of the oldest entry kept.
func (f sealedDoc) first() int {
	f.t.Helper()
	history, err := f.s.SealedHistory(f.t.Context(), f.id, documents.Entry{}, 1)
	if err != nil || len(history) != 1 {
		f.t.Fatalf("the oldest entry: %+v %v", history, err)
	}
	return history[0].Version
}

func (f sealedDoc) object(version int, by uuid.UUID) (documents.Entry, bool) {
	f.t.Helper()
	e, stored := f.entry(documents.EntryObjection, version, by, 0), false
	f.in(func(ctx context.Context, tx documents.Store) error {
		var err error
		stored, err = tx.InsertObjection(ctx, e)
		return err
	})
	return e, stored
}

func (f sealedDoc) sealing() documents.Sealing {
	f.t.Helper()
	all, err := f.s.Sealings(f.t.Context(), []uuid.UUID{f.id, uuid.NewV7()})
	if err != nil || len(all) != 1 {
		f.t.Fatalf("sealings: %+v %v", all, err)
	}
	return all[f.id]
}

// versions are those of the entries after one, read in pages of up to
// limit entries and bytes.
func (f sealedDoc) versions(after, limit, bytes int) []int {
	f.t.Helper()
	page, err := f.s.SealedAfter(f.t.Context(), f.id, after, limit, bytes)
	if err != nil {
		f.t.Fatal(err)
	}
	out := []int{}
	for _, e := range page {
		out = append(out, e.Version)
	}
	return out
}

func holdsSealed(t *testing.T, s documents.Store) {
	f := newSealedDoc(t, s)
	second, stored := f.append(documents.EntryCommit, 2, time.Hour, 1)
	if _, again := f.append(documents.EntryCommit, 2, time.Hour, 1); !stored || again {
		t.Errorf("a second entry of a version was stored: %t %t", stored, again)
	}
	f.append(documents.EntrySnapshot, 3, 2*time.Hour, 2)
	d, err := s.Document(t.Context(), f.id)
	if err != nil || d.Version != 3 || !d.UpdatedAt.Equal(at.Add(time.Hour)) {
		t.Errorf("the document: %+v %v; a snapshot is no change of its text", d, err)
	}
	if got := f.sealing(); got != (documents.Sealing{Snapshot: 3, Epoch: 2}) {
		t.Errorf("sealing: %+v", got)
	}
	for name, page := range map[string]struct{ got, want int }{
		"all":              {len(f.versions(0, 5, 1<<20)), 3},
		"by count":         {len(f.versions(0, 2, 1<<20)), 2},
		"by size":          {len(f.versions(0, 5, 101)), 2},
		"the first always": {len(f.versions(0, 5, 1)), 1},
		"from the middle":  {f.versions(1, 5, 1<<20)[0], 2},
	} {
		if page.got != page.want {
			t.Errorf("%s: %d, want %d", name, page.got, page.want)
		}
	}
	known, err := s.SealedByRef(t.Context(), f.id, second.Ref)
	if err != nil || known.Version != 2 || known.Sealed != second.Sealed || known.By != f.ada {
		t.Errorf("by ref: %+v %v", known, err)
	}
	if _, err := s.SealedByRef(t.Context(), f.id, uuid.NewV7()); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("an unknown ref: %v", err)
	}
	snapshots, err := s.Snapshots(t.Context(), f.id, 0, 5)
	older, olderErr := s.Snapshots(t.Context(), f.id, 3, 5)
	if err != nil || olderErr != nil || len(snapshots) != 2 || snapshots[0].Version != 3 || len(older) != 1 || older[0].Authors[0] != f.ada {
		t.Errorf("snapshots: %+v %v, %+v %v", snapshots, err, older, olderErr)
	}
	due, err := s.Unsaved(t.Context(), at.Add(24*time.Hour), 1, 1, 5)
	if err != nil || len(due) != 0 {
		t.Errorf("the server would keep a version of what it cannot read: %v %v", due, err)
	}
}

// holdsSealedUnsearched: the search has no index of a sealed document, not
// even one it is given, so it finds none.
func holdsSealedUnsearched(t *testing.T, s documents.Store) {
	f := newSealedDoc(t, s)
	f.append(documents.EntryCommit, 2, time.Hour, 1)
	d, err := s.Document(t.Context(), f.id)
	if err != nil {
		t.Fatal(err)
	}
	h := searched{t, s, d.ChannelID}
	h.stale()
	h.index(d, index("encrypted", "word"))
	for _, behind := range []bool{false, true} {
		h.finds(func(q *documents.Found) { q.Behind = behind }, []string{"word"})
	}
}

func holdsObjections(t *testing.T, s documents.Store) {
	f, ben := newSealedDoc(t, s), uuid.NewV7()
	first, stored := f.object(1, f.ada)
	if _, again := f.object(1, f.ada); !stored || again {
		t.Errorf("a member's second objection was stored: %t %t", stored, again)
	}
	f.object(1, ben)
	if got := f.sealing(); !got.Contested {
		t.Errorf("objected to: %+v", got)
	}
	all, err := s.Objections(t.Context(), f.id, 1, uuid.UUID{}, 5, 1<<20)
	rest, restErr := s.Objections(t.Context(), f.id, 1, all[0].Ref, 5, 1<<20)
	if err != nil || restErr != nil || len(all) != 2 || len(rest) != 1 || rest[0].Ref != all[1].Ref || all[0].Kind != documents.EntryObjection {
		t.Errorf("objections: %+v %v, %+v %v", all, err, rest, restErr)
	}
	known, err := s.SealedByRef(t.Context(), f.id, first.Ref)
	if err != nil || known.Kind != documents.EntryObjection || known.Version != 1 {
		t.Errorf("an objection by ref: %+v %v", known, err)
	}
	f.append(documents.EntrySettling, 2, time.Hour, 1)
	if got := f.sealing(); got.Contested || !got.Settled {
		t.Errorf("settled: %+v", got)
	}
	holdsSealers(t, f, ben)
}

// holdsSealers checks what a person's export reads and their erasure drops.
func holdsSealers(t *testing.T, f sealedDoc, ben uuid.UUID) {
	t.Helper()
	ctx, s := t.Context(), f.s
	mine, err := s.SealedBy(ctx, f.ada, documents.Entry{}, 5)
	if err != nil || len(mine) != 3 {
		t.Fatalf("a person's entries: %+v %v", mine, err)
	}
	next, err := s.SealedBy(ctx, f.ada, mine[0], 1)
	if err != nil || len(next) != 1 || next[0].Ref != mine[1].Ref {
		t.Errorf("their next page: %+v %v", next, err)
	}
	history, err := s.SealedHistory(ctx, f.id, documents.Entry{}, 5)
	if err != nil || len(history) != 4 || history[0].Version != 1 || history[3].Kind != documents.EntrySettling {
		t.Fatalf("all that was sealed: %+v %v", history, err)
	}
	if rest, err := s.SealedHistory(ctx, f.id, history[2], 5); err != nil || len(rest) != 1 || rest[0].Ref != history[3].Ref {
		t.Errorf("behind the third: %+v %v", rest, err)
	}
	people := []uuid.UUID{ben}
	named, err := s.Naming(ctx, people, []uuid.UUID{f.id})
	all, allErr := s.NamingAfter(ctx, people, uuid.UUID{}, 5)
	who, whoErr := s.NamedPeople(ctx, uuid.UUID{}, 5)
	held, heldErr := s.HeldChannels(ctx, nil, people, time.Time{}, time.Time{})
	if err := errors.Join(err, allErr, whoErr, heldErr); err != nil || len(named) != 1 || len(all) != 1 || !slices.Contains(who, ben) || len(held) != 1 {
		t.Errorf("who objected is not found: %v %v %v %v %v", named, all, who, held, err)
	}
	forget(ctx, t, s, f.ada, f.id)
	forget(ctx, t, s, ben, f.id)
	left, err := s.Objections(ctx, f.id, 1, uuid.UUID{}, 5, 1<<20)
	if err != nil || len(left) != 2 || left[0].By != (uuid.UUID{}) || left[1].By != (uuid.UUID{}) {
		t.Errorf("objections once their members are erased: %+v %v", left, err)
	}
	if mine, err = s.SealedBy(ctx, f.ada, documents.Entry{}, 5); err != nil || len(mine) != 0 {
		t.Errorf("a person's entries once erased: %+v %v", mine, err)
	}
}

func holdsDue(t *testing.T, s documents.Store) {
	f := newSealedDoc(t, s)
	mark := func(channel uuid.UUID, before time.Duration) int {
		t.Helper()
		var ds []documents.Document
		f.in(func(ctx context.Context, tx documents.Store) error {
			var err error
			ds, err = tx.MarkDue(ctx, channel, at.Add(before))
			return err
		})
		return len(ds)
	}
	if n := mark(uuid.UUID{}, time.Hour); n != 0 {
		t.Error("a text nobody changed since needs no other snapshot")
	}
	f.append(documents.EntryCommit, 2, time.Minute, 1)
	for name, c := range map[string]struct {
		channel uuid.UUID
		before  time.Duration
	}{"another conversation": {uuid.NewV7(), time.Hour}, "a snapshot young enough": {uuid.UUID{}, 0}} {
		if n := mark(c.channel, c.before); n != 0 {
			t.Errorf("%s is due", name)
		}
	}
	if first, again := mark(uuid.UUID{}, time.Hour), mark(uuid.UUID{}, time.Hour); first != 1 || again != 0 || !f.sealing().Due {
		t.Errorf("due: %d, then %d, %+v", first, again, f.sealing())
	}
	prune := func(before time.Duration) {
		t.Helper()
		cut := documents.Cut{Versions: at.Add(before)}
		count := func() int { return len(f.versions(f.first()-1, 5, 1<<20)) }
		was, found := count(), versioned{t, s, f.id}.prunable(cut)
		f.in(func(ctx context.Context, tx documents.Store) error { return tx.Prune(ctx, f.id, cut) })
		if gone := count() < was; gone != found {
			t.Errorf("prunable before %s: %t, but pruned: %t", before, found, gone)
		}
	}
	prune(time.Hour)
	if n := len(f.versions(0, 5, 1<<20)); n != 2 {
		t.Errorf("%d entries, want both: no later snapshot covers them", n)
	}
	f.append(documents.EntrySnapshot, 3, 2*time.Hour, 1)
	f.object(3, f.ada)
	prune(time.Hour)
	if n := len(f.versions(0, 5, 1<<20)); n != 3 {
		t.Errorf("%d entries, want all: the snapshot is contested", n)
	}
	f.append(documents.EntrySettling, 4, 3*time.Hour, 1)
	prune(30 * time.Second)
	if got := f.versions(1, 5, 1<<20); len(got) != 3 || len(f.versions(0, 5, 1<<20)) != 0 {
		t.Errorf("after the first is gone: %v", got)
	}
	prune(24 * time.Hour)
	if got := f.versions(2, 5, 1<<20); len(got) != 2 || len(f.versions(1, 5, 1<<20)) != 0 || f.sealing().Due {
		t.Errorf("left: %v, %+v; want the newest snapshot and what follows", got, f.sealing())
	}
}
