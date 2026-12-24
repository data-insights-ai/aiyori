// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documentstest

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

// index is an index of a title and blocks, whose words are folded already.
func index(title string, blocks ...string) documents.Index {
	x := documents.Index{Words: map[string]int{}}
	for i, text := range append([]string{title}, blocks...) {
		for word := range strings.FieldsSeq(text) {
			x.Words[word]++
		}
		x.Pieces = append(x.Pieces, documents.Piece{Place: i - 1, Text: text, Folded: " " + text + " "})
	}
	return x
}

// searched is a store with documents and their indexes in one channel.
type searched struct {
	t       *testing.T
	s       documents.Store
	channel uuid.UUID
}

// add keeps a document changed so many minutes after at, with x unless it
// has no words.
func (h searched) add(minute int, x documents.Index) documents.Document {
	h.t.Helper()
	d := document(h.channel, uuid.NewV7())
	d.UpdatedAt = at.Add(time.Duration(minute) * time.Minute)
	if err := insert(h.t.Context(), h.t, h.s, d, 50); err != nil {
		h.t.Fatal(err)
	}
	if len(x.Words) > 0 {
		h.index(d, x)
	}
	return d
}

func (h searched) index(d documents.Document, x documents.Index) {
	h.t.Helper()
	if err := h.s.SetIndex(h.t.Context(), d, x); err != nil {
		h.t.Fatal(err)
	}
}

func (h searched) stale(want ...uuid.UUID) {
	h.t.Helper()
	got, err := h.s.Unindexed(h.t.Context(), documents.SchemaVersion, 5)
	if err != nil || !slices.Equal(got, want) {
		h.t.Errorf("not indexed: %v %v, want %v", got, err, want)
	}
}

func (h searched) hits(change func(*documents.Found), phrases ...string) []documents.Hit {
	h.t.Helper()
	f := documents.Found{ChannelIDs: []uuid.UUID{h.channel}, Limit: 5}
	for _, p := range phrases {
		f.Phrases = append(f.Phrases, strings.Fields(p))
	}
	change(&f)
	got, err := h.s.Find(h.t.Context(), f)
	if err != nil {
		h.t.Fatal(err)
	}
	return got
}

func (h searched) finds(change func(*documents.Found), phrases []string, want ...uuid.UUID) {
	h.t.Helper()
	var got []uuid.UUID
	for _, hit := range h.hits(change, phrases...) {
		got = append(got, hit.ID)
	}
	if !slices.Equal(got, want) {
		h.t.Errorf("%q finds %v, want %v", phrases, got, want)
	}
}

func asIs(*documents.Found) {}

func holdsIndex(t *testing.T, s documents.Store) {
	h := searched{t, s, uuid.NewV7()}
	plan, budget := h.add(0, documents.Index{}), h.add(1, documents.Index{})
	h.stale(budget.ID, plan.ID)
	h.finds(asIs, []string{"launch"})
	h.index(plan, index("plan", "launch it", "", "friday"))
	h.index(budget, index("budget", "launches", "money"))
	h.stale()

	h.finds(asIs, []string{"launch"}, budget.ID, plan.ID)
	h.finds(func(f *documents.Found) { f.Limit = 1 }, []string{"launch"}, budget.ID)
	h.finds(asIs, []string{"launch", "fri"}, plan.ID)
	h.finds(asIs, []string{"i"})
	h.finds(func(f *documents.Found) { f.Any = true }, []string{"money", "friday"}, budget.ID, plan.ID)
	h.finds(func(f *documents.Found) { f.Since = budget.UpdatedAt }, []string{"launch"}, budget.ID)
	h.finds(func(f *documents.Found) { f.Until = budget.UpdatedAt }, []string{"launch"}, plan.ID)
	h.finds(func(f *documents.Found) { f.ChannelIDs = []uuid.UUID{uuid.NewV7()} }, []string{"launch"})
}

// Behind the document, its index shows nothing, but says where to look.
func holdsBehind(t *testing.T, s documents.Store) {
	h, ctx := searched{t, s, uuid.NewV7()}, t.Context()
	plan, budget := h.add(0, index("plan", "launch it")), h.add(1, index("budget", "launches"))
	renamed, err := s.Rename(ctx, plan.ID, "party", uuid.NewV7(), at.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	h.stale(plan.ID)
	h.finds(asIs, []string{"launch"}, budget.ID)
	f := documents.Found{Phrases: [][]string{{"launch"}}, ChannelIDs: []uuid.UUID{h.channel}, Limit: 5}
	for bytes, want := range map[int][]uuid.UUID{1 << 10: {plan.ID}, 1: nil} {
		if got, err := s.Behind(ctx, f, bytes); err != nil || !slices.Equal(got, want) {
			t.Errorf("behind, up to %d bytes: %v %v, want %v", bytes, got, err, want)
		}
	}
	// A commit within the same instant is told by the version.
	twin := h.add(0, index("twin"))
	if _, ok := appended(ctx, t, s, twin.ID, uuid.NewV7(), uuid.NewV7(), 1); !ok {
		t.Fatal("not stored")
	}
	h.finds(asIs, []string{"twin"})
	h.index(plan, index("plan", "late")) // of a version that is no longer the document's
	h.finds(asIs, []string{"late"})
	h.index(renamed, index("party"))
	h.stale()
	h.index(renamed, index("again")) // another process was first
	h.finds(asIs, []string{"again"})
	h.finds(asIs, []string{"party"}, plan.ID)

	if err := s.InTx(ctx, func(ctx context.Context, tx documents.Store) error { return tx.Delete(ctx, budget.ID) }); err != nil {
		t.Fatal(err)
	}
	h.finds(asIs, []string{"launch"})

	if got, err := s.Unindexed(ctx, documents.SchemaVersion-1, 5); err != nil || len(got) != 0 {
		t.Errorf("a later schema: %v %v", got, err)
	}
	h.add(2, documents.Index{})
	if got, err := s.Unindexed(ctx, documents.SchemaVersion-1, 5); err != nil || len(got) != 0 {
		t.Errorf("a later schema: %v %v", got, err)
	}
}

// The best hits come before the limit, however many newer ones match less,
// and a phrase's words must follow each other.
func holdsRank(t *testing.T, s documents.Store) {
	h := searched{t, s, uuid.NewV7()}
	best := h.add(0, index("plan", "intro", "when does the zeppelin leave", "the zeppelin"))
	often := h.add(1, index("the the", "the"))
	for i := range 6 {
		h.add(2+i, index("notes", "leave zeppelin the"))
	}
	anyOf := func(limit int) func(*documents.Found) {
		return func(f *documents.Found) { f.Any, f.ByRank, f.Limit = true, true, limit }
	}
	h.finds(anyOf(1), []string{"when", "does", "the", "zeppelin", "leave"}, best.ID)
	h.finds(func(f *documents.Found) { f.ByRank, f.Limit = true, 1 }, []string{"the"}, often.ID)
	h.finds(func(f *documents.Found) { f.Limit = 1 }, []string{"the zepp"}, best.ID)
	h.finds(asIs, []string{"zeppelin does"})

	for _, c := range []struct {
		phrases []string
		want    documents.Match
	}{
		{[]string{"zeppelin", "leave"}, documents.Match{Found: 2, Place: 1, Text: "when does the zeppelin leave"}},
		{[]string{"the zeppelin", "intro", "plan"}, documents.Match{Found: 3, Place: 0, Text: "intro"}},
		{[]string{"plan"}, documents.Match{Found: 1, Place: documents.TitlePlace, Text: "intro"}},
	} {
		got := h.hits(func(f *documents.Found) { f.Until = often.UpdatedAt }, c.phrases...)
		if len(got) != 1 || got[0].Match != c.want || got[0].ID != best.ID || got[0].MessageID != best.MessageID || got[0].Title != best.Title {
			t.Errorf("%q: %+v, want %+v", c.phrases, got, c.want)
		}
	}
}
