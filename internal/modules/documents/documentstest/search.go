// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documentstest

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

// words are a document's in the index, with the UpdatedAt they are of.
type words struct {
	of   time.Time
	list []string
}

// Unindexed implements documents.Store.
func (s *Store) Unindexed(ctx context.Context, limit int) ([]uuid.UUID, error) {
	return locked(ctx, s, func(t tx) ([]uuid.UUID, error) { return t.Unindexed(ctx, limit) })
}

// SetWords implements documents.Store.
func (s *Store) SetWords(ctx context.Context, d documents.Document, list []string) error {
	defer s.lock(ctx)()
	return tx{s}.SetWords(ctx, d, list)
}

// Find implements documents.Store.
func (s *Store) Find(ctx context.Context, f documents.Found) ([]uuid.UUID, error) {
	return locked(ctx, s, func(t tx) ([]uuid.UUID, error) { return t.Find(ctx, f) })
}

func (t tx) Unindexed(_ context.Context, limit int) ([]uuid.UUID, error) {
	return t.newest(limit, func(d documents.Document) bool { return !t.s.docs[d.ID].words.of.Equal(d.UpdatedAt) }), nil
}

func (t tx) SetWords(_ context.Context, d documents.Document, list []string) error {
	k, ok := t.s.docs[d.ID]
	if ok && k.UpdatedAt.Equal(d.UpdatedAt) {
		k.words = words{of: d.UpdatedAt, list: slices.Clone(list)}
		t.s.docs[d.ID] = k
	}
	return nil
}

func (t tx) Find(_ context.Context, f documents.Found) ([]uuid.UUID, error) {
	return t.newest(f.Limit, func(d documents.Document) bool {
		has := func(q string) bool {
			return slices.ContainsFunc(t.s.docs[d.ID].words.list, func(w string) bool {
				return w == q || utf8.RuneCountInString(q) > 1 && strings.HasPrefix(w, q)
			})
		}
		lacks := func(q string) bool { return !has(q) }
		return slices.Contains(f.ChannelIDs, d.ChannelID) &&
			(f.Since.IsZero() || !d.UpdatedAt.Before(f.Since)) && (f.Until.IsZero() || d.UpdatedAt.Before(f.Until)) &&
			(f.Any && slices.ContainsFunc(f.Words, has) || !f.Any && !slices.ContainsFunc(f.Words, lacks))
	}), nil
}

// newest are up to limit documents keep takes, by their last change.
func (t tx) newest(limit int, keep func(documents.Document) bool) []uuid.UUID {
	list := t.where(keep)
	slices.Reverse(list)
	slices.SortStableFunc(list, func(a, b documents.Document) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
	out := []uuid.UUID{}
	for _, d := range list[:min(limit, len(list))] {
		out = append(out, d.ID)
	}
	return out
}
