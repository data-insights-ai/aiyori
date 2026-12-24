// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documentstest

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

// indexed is a document's index, with the UpdatedAt it is of.
type indexed struct {
	of      time.Time
	version int
	documents.Index
}

// Unindexed implements documents.Store.
func (s *Store) Unindexed(ctx context.Context, schema, limit int) ([]uuid.UUID, error) {
	return locked(ctx, s, func(t tx) ([]uuid.UUID, error) { return t.Unindexed(ctx, schema, limit) })
}

// SetIndex implements documents.Store.
func (s *Store) SetIndex(ctx context.Context, d documents.Document, x documents.Index) error {
	defer s.lock(ctx)()
	return tx{s}.SetIndex(ctx, d, x)
}

// Find implements documents.Store.
func (s *Store) Find(ctx context.Context, f documents.Found) ([]documents.Hit, error) {
	return locked(ctx, s, func(t tx) ([]documents.Hit, error) { return t.Find(ctx, f) })
}

// Behind implements documents.Store.
func (s *Store) Behind(ctx context.Context, f documents.Found, bytes int) ([]uuid.UUID, error) {
	return locked(ctx, s, func(t tx) ([]uuid.UUID, error) { return t.Behind(ctx, f, bytes) })
}

// behind reports whether the document changed since its index was written.
func (k kept) behind() bool {
	return !k.index.of.Equal(k.UpdatedAt) || k.index.version != k.Version
}

func (t tx) Unindexed(_ context.Context, schema, limit int) ([]uuid.UUID, error) {
	return ids(t.newest(limit, func(k kept) bool { return !k.index.of.Equal(k.UpdatedAt) && k.state.Schema <= schema })), nil
}

func (t tx) SetIndex(_ context.Context, d documents.Document, x documents.Index) error {
	k, ok := t.s.docs[d.ID]
	if ok && k.UpdatedAt.Equal(d.UpdatedAt) && !k.index.of.Equal(d.UpdatedAt) {
		k.index = indexed{of: d.UpdatedAt, version: d.Version, Index: x}
		t.s.docs[d.ID] = k
	}
	return nil
}

func (t tx) Find(_ context.Context, f documents.Found) ([]documents.Hit, error) {
	var out []documents.Hit
	often := map[uuid.UUID]int{}
	for _, d := range t.newest(len(t.s.docs), func(k kept) bool { return !k.behind() && within(k, f) }) {
		x := t.s.docs[d.ID].index
		if m, ok := x.Match(f); ok {
			out = append(out, documents.Hit{Document: d, Match: m})
			often[d.ID] = times(x.Index, f)
		}
	}
	if f.ByRank {
		slices.SortStableFunc(out, func(a, b documents.Hit) int {
			return cmp.Or(cmp.Compare(b.Found, a.Found), cmp.Compare(often[b.ID], often[a.ID]))
		})
	}
	return out[:min(f.Limit, len(out))], nil
}

func (t tx) Behind(_ context.Context, f documents.Found, bytes int) ([]uuid.UUID, error) {
	f.Any = true
	return ids(t.newest(f.Limit, func(k kept) bool {
		_, ok := k.index.Match(f)
		return ok && k.behind() && within(k, f) && len(k.state.Tree) <= bytes
	})), nil
}

// times is how often the words of f stand in a document.
func times(x documents.Index, f documents.Found) int {
	n := 0
	for word, times := range x.Words {
		for _, phrase := range f.Phrases {
			for _, w := range phrase {
				if word == w || len(w) > 1 && strings.HasPrefix(word, w) {
					n += times
				}
			}
		}
	}
	return n
}

// within reports whether a document is in f's channels and time.
func within(k kept, f documents.Found) bool {
	return slices.Contains(f.ChannelIDs, k.ChannelID) &&
		(f.Since.IsZero() || !k.UpdatedAt.Before(f.Since)) && (f.Until.IsZero() || k.UpdatedAt.Before(f.Until))
}

// newest are up to limit documents keep takes, by their last change.
func (t tx) newest(limit int, keep func(kept) bool) []documents.Document {
	list := t.where(func(d documents.Document) bool { return keep(t.s.docs[d.ID]) })
	slices.Reverse(list)
	slices.SortStableFunc(list, func(a, b documents.Document) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
	return list[:min(limit, len(list))]
}
