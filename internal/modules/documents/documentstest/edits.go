// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documentstest

import (
	"cmp"
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

// Edits implements documents.EditStore.
func (s *Store) Edits(ctx context.Context, documentID uuid.UUID) ([]documents.Edit, error) {
	return locked(ctx, s, func(t tx) ([]documents.Edit, error) { return t.Edits(ctx, documentID) })
}

// Edit implements documents.EditStore.
func (s *Store) Edit(ctx context.Context, id uuid.UUID) (documents.Edit, error) {
	defer s.lock(ctx)()
	return tx{s}.Edit(ctx, id)
}

// InsertEdit implements documents.EditStore.
func (s *Store) InsertEdit(context.Context, documents.Edit) error { return errNoTx }

// AcceptEdit implements documents.EditStore.
func (s *Store) AcceptEdit(context.Context, documents.Edit) error { return errNoTx }

// MoveEdits implements documents.EditStore.
func (s *Store) MoveEdits(context.Context, int, []documents.Edit) error { return errNoTx }

// DeleteEdits implements documents.EditStore.
func (s *Store) DeleteEdits(context.Context, []uuid.UUID) (int, error) { return 0, errNoTx }

// TrimEdits implements documents.EditStore.
func (s *Store) TrimEdits(context.Context, uuid.UUID, int) error { return errNoTx }

// Suggestions implements documents.EditStore.
func (s *Store) Suggestions(ctx context.Context, channelIDs []uuid.UUID, afterAt time.Time, afterID uuid.UUID, limit int) ([]documents.Edit, error) {
	return locked(ctx, s, func(t tx) ([]documents.Edit, error) { return t.Suggestions(ctx, channelIDs, afterAt, afterID, limit) })
}

func byAge(a, b documents.Edit) int { return cmp.Or(a.At.Compare(b.At), a.ID.Compare(b.ID)) }

func (t tx) Edits(_ context.Context, documentID uuid.UUID) ([]documents.Edit, error) {
	return slices.SortedFunc(slices.Values(t.s.docs[documentID].edits), byAge), nil
}

func (t tx) Edit(_ context.Context, id uuid.UUID) (documents.Edit, error) {
	for _, d := range t.s.docs {
		for _, e := range d.edits {
			if e.ID == id {
				return e, nil
			}
		}
	}
	return documents.Edit{}, documents.ErrNotFound
}

// change gives fn the edits of a document to change.
func (t tx) change(documentID uuid.UUID, fn func([]documents.Edit) []documents.Edit) {
	d := t.s.docs[documentID]
	d.edits = fn(slices.Clone(d.edits))
	t.s.docs[documentID] = d
}

func (t tx) InsertEdit(_ context.Context, e documents.Edit) error {
	e.ChannelID = t.s.docs[e.DocumentID].ChannelID
	t.change(e.DocumentID, func(all []documents.Edit) []documents.Edit { return append(all, e) })
	return nil
}

func (t tx) AcceptEdit(ctx context.Context, e documents.Edit) error {
	if old, err := t.Edit(ctx, e.ID); err != nil || !old.Suggested {
		return documents.ErrNotFound
	}
	t.change(e.DocumentID, func(all []documents.Edit) []documents.Edit {
		i := slices.IndexFunc(all, func(o documents.Edit) bool { return o.ID == e.ID })
		old := all[i]
		old.Suggested, old.AcceptedBy, old.Version, old.Places, old.Text = false, e.AcceptedBy, e.Version, e.Places, e.Text
		all[i] = old
		return all
	})
	return nil
}

func (t tx) MoveEdits(_ context.Context, version int, edits []documents.Edit) error {
	for _, e := range edits {
		t.change(e.DocumentID, func(all []documents.Edit) []documents.Edit {
			for i, o := range all {
				if o.ID == e.ID && o.Version < version {
					all[i].Version, all[i].Places = version, e.Places
				}
			}
			return all
		})
	}
	return nil
}

func (t tx) DeleteEdits(_ context.Context, ids []uuid.UUID) (int, error) {
	n := 0
	for id := range t.s.docs {
		t.change(id, func(all []documents.Edit) []documents.Edit {
			return slices.DeleteFunc(all, func(e documents.Edit) bool {
				found := slices.Contains(ids, e.ID)
				if found {
					n++
				}
				return found
			})
		})
	}
	return n, nil
}

func (t tx) TrimEdits(_ context.Context, documentID uuid.UUID, keep int) error {
	t.change(documentID, func(all []documents.Edit) []documents.Edit {
		inEffect := slices.DeleteFunc(slices.SortedFunc(slices.Values(all), byAge), func(e documents.Edit) bool { return e.Suggested })
		old := inEffect[:max(0, len(inEffect)-keep)]
		return slices.DeleteFunc(all, func(e documents.Edit) bool {
			return slices.ContainsFunc(old, func(o documents.Edit) bool { return o.ID == e.ID })
		})
	})
	return nil
}

func (t tx) Suggestions(_ context.Context, channelIDs []uuid.UUID, afterAt time.Time, afterID uuid.UUID, limit int) ([]documents.Edit, error) {
	var out []documents.Edit
	for _, d := range t.s.docs {
		for _, e := range d.edits {
			if e.Suggested && slices.Contains(channelIDs, d.ChannelID) && byAge(e, documents.Edit{At: afterAt, ID: afterID}) > 0 {
				out = append(out, e)
			}
		}
	}
	slices.SortFunc(out, byAge)
	return out[:min(limit, len(out))], nil
}
