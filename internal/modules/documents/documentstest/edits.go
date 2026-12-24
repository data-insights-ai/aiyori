// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documentstest

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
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
func (s *Store) DeleteEdits(context.Context, []uuid.UUID, bool) (int, error) { return 0, errNoTx }

// EditsOver implements documents.EditStore.
func (s *Store) EditsOver(ctx context.Context, documentID uuid.UUID, keep, bytes int) ([]uuid.UUID, error) {
	return locked(ctx, s, func(t tx) ([]uuid.UUID, error) { return t.EditsOver(ctx, documentID, keep, bytes) })
}

// LastEdit implements documents.EditStore.
func (s *Store) LastEdit(ctx context.Context, documentID uuid.UUID) (time.Time, error) {
	return locked(ctx, s, func(t tx) (time.Time, error) { return t.LastEdit(ctx, documentID) })
}

// RejectEdit implements documents.EditStore.
func (s *Store) RejectEdit(context.Context, uuid.UUID, bool) error { return errNoTx }

// EditsAfter implements documents.EditStore.
func (s *Store) EditsAfter(ctx context.Context, documentID, after uuid.UUID, limit int) ([]documents.Edit, error) {
	return locked(ctx, s, func(t tx) ([]documents.Edit, error) { return t.EditsAfter(ctx, documentID, after, limit) })
}

// EditsBy implements documents.EditStore.
func (s *Store) EditsBy(ctx context.Context, person, after uuid.UUID, limit int) ([]documents.Edit, error) {
	return locked(ctx, s, func(t tx) ([]documents.Edit, error) { return t.EditsBy(ctx, person, after, limit) })
}

// SuggestedIn implements documents.EditStore.
func (s *Store) SuggestedIn(ctx context.Context, documentID uuid.UUID) (n, bytes int, err error) {
	defer s.lock(ctx)()
	return tx{s}.SuggestedIn(ctx, documentID)
}

// Suggestions implements documents.EditStore.
func (s *Store) Suggestions(ctx context.Context, channelIDs []uuid.UUID, afterAt time.Time, afterID uuid.UUID, limit int) ([]documents.Edit, error) {
	return locked(ctx, s, func(t tx) ([]documents.Edit, error) { return t.Suggestions(ctx, channelIDs, afterAt, afterID, limit) })
}

func byAge(a, b documents.Edit) int { return cmp.Or(a.At.Compare(b.At), a.ID.Compare(b.ID)) }

func (t tx) Edits(_ context.Context, documentID uuid.UUID) ([]documents.Edit, error) {
	all := slices.SortedFunc(slices.Values(t.s.docs[documentID].edits), byAge)
	return slices.DeleteFunc(all, func(e documents.Edit) bool { return e.Rejected || e.Removed }), nil
}

func (t tx) Edit(_ context.Context, id uuid.UUID) (documents.Edit, error) {
	for _, d := range t.s.docs {
		for _, e := range d.edits {
			if e.ID == id && !e.Removed {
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

func (t tx) InsertEdit(ctx context.Context, e documents.Edit) error {
	if _, err := t.Edit(ctx, e.ID); err == nil {
		return documents.ErrTaken
	}
	for id := range t.s.docs {
		t.change(id, func(all []documents.Edit) []documents.Edit {
			for i := range all {
				if all[i].ID == e.ID {
					all[i].ID = uuid.NewV7()
				}
			}
			return all
		})
	}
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

func (t tx) DeleteEdits(_ context.Context, ids []uuid.UUID, held bool) (int, error) {
	n := 0
	for id := range t.s.docs {
		t.change(id, func(all []documents.Edit) []documents.Edit {
			for i, e := range all {
				if slices.Contains(ids, e.ID) && !e.Removed {
					all[i].Removed = true
					n++
				}
			}
			return slices.DeleteFunc(all, func(e documents.Edit) bool { return !held && slices.Contains(ids, e.ID) })
		})
	}
	return n, nil
}

func (t tx) RejectEdit(ctx context.Context, id uuid.UUID, keepText bool) error {
	e, err := t.Edit(ctx, id)
	if err != nil || !e.Suggested {
		return documents.ErrNotFound
	}
	t.change(e.DocumentID, func(all []documents.Edit) []documents.Edit {
		i := slices.IndexFunc(all, func(o documents.Edit) bool { return o.ID == id })
		all[i].Suggested, all[i].Rejected = false, true
		if !keepText {
			all[i] = withoutText(all[i])
		}
		return all
	})
	return nil
}

// editsWhere are up to limit edits keep takes, by id behind after.
func (t tx) editsWhere(after uuid.UUID, limit int, keep func(documents.Edit) bool) []documents.Edit {
	var out []documents.Edit
	for _, d := range t.s.docs {
		for _, e := range d.edits {
			if e.ID.Compare(after) > 0 && keep(e) {
				out = append(out, e)
			}
		}
	}
	slices.SortFunc(out, func(a, b documents.Edit) int { return a.ID.Compare(b.ID) })
	return out[:min(limit, len(out))]
}

func (t tx) EditsAfter(_ context.Context, documentID, after uuid.UUID, limit int) ([]documents.Edit, error) {
	return t.editsWhere(after, limit, func(e documents.Edit) bool { return e.DocumentID == documentID }), nil
}

func (t tx) EditsBy(_ context.Context, person, after uuid.UUID, limit int) ([]documents.Edit, error) {
	return t.editsWhere(after, limit, func(e documents.Edit) bool { return !e.Removed && (e.For == person || e.AcceptedBy == person) }), nil
}

func (t tx) SuggestedIn(_ context.Context, documentID uuid.UUID) (n, bytes int, err error) {
	for _, e := range t.s.docs[documentID].edits {
		if e.Suggested && !e.Removed {
			n, bytes = n+1, bytes+len(e.Text)
		}
	}
	return n, bytes, nil
}

func (t tx) EditsOver(_ context.Context, documentID uuid.UUID, keep, bytes int) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for _, rejected := range []bool{false, true} {
		n, newer := 0, 0
		for _, e := range slices.Backward(slices.SortedFunc(slices.Values(t.s.docs[documentID].edits), byAge)) {
			if e.Suggested || e.Removed || e.Rejected != rejected || rejected && string(e.Text) != "[]" {
				continue
			}
			if n >= keep || newer >= bytes {
				out = append(out, e.ID)
			}
			n, newer = n+1, newer+len(e.Text)
		}
	}
	return out, nil
}

func (t tx) LastEdit(_ context.Context, documentID uuid.UUID) (time.Time, error) {
	return t.s.docs[documentID].edited(), nil
}

// edited is when automation last edited the document or suggested to.
func (d kept) edited() time.Time {
	var at time.Time
	for _, e := range d.edits {
		if e.At.After(at) {
			at = e.At
		}
	}
	return at
}

func withoutText(e documents.Edit) documents.Edit {
	e.Text, e.Places, e.Foreign = jsontext.Value("[]"), []documents.Range{}, nil
	return e
}

func (t tx) Suggestions(_ context.Context, channelIDs []uuid.UUID, afterAt time.Time, afterID uuid.UUID, limit int) ([]documents.Edit, error) {
	var out []documents.Edit
	for _, d := range t.s.docs {
		for _, e := range d.edits {
			if e.Suggested && !e.Removed && slices.Contains(channelIDs, d.ChannelID) && byAge(e, documents.Edit{At: afterAt, ID: afterID}) > 0 {
				out = append(out, e)
			}
		}
	}
	slices.SortFunc(out, byAge)
	return out[:min(limit, len(out))], nil
}
