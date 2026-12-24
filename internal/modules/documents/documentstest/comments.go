// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documentstest

import (
	"context"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

// Comments implements documents.Store.
func (s *Store) Comments(ctx context.Context, id uuid.UUID) ([]documents.Comment, error) {
	return locked(ctx, s, func(t tx) ([]documents.Comment, error) { return t.Comments(ctx, id) })
}

// InsertComment implements documents.Store.
func (s *Store) InsertComment(context.Context, documents.Comment) error { return errNoTx }

// MoveComments implements documents.Store.
func (s *Store) MoveComments(context.Context, int, []documents.Comment) error { return errNoTx }

// DeleteComments implements documents.Store.
func (s *Store) DeleteComments(context.Context, []uuid.UUID) error { return errNoTx }

// CommentsAmong implements documents.Store.
func (s *Store) CommentsAmong(ctx context.Context, messageIDs []uuid.UUID) ([]documents.Comment, error) {
	return locked(ctx, s, func(t tx) ([]documents.Comment, error) { return t.CommentsAmong(ctx, messageIDs) })
}

func (t tx) CommentsAmong(_ context.Context, messageIDs []uuid.UUID) ([]documents.Comment, error) {
	var out []documents.Comment
	for _, d := range t.s.docs {
		for _, c := range d.comments {
			if slices.Contains(messageIDs, c.MessageID) {
				out = append(out, c)
			}
		}
	}
	slices.SortFunc(out, func(a, b documents.Comment) int { return a.MessageID.Compare(b.MessageID) })
	return out, nil
}

func (t tx) Comments(_ context.Context, id uuid.UUID) ([]documents.Comment, error) {
	return slices.Clone(t.s.docs[id].comments), nil
}

func (t tx) InsertComment(_ context.Context, c documents.Comment) error {
	d := t.s.docs[c.DocumentID]
	d.comments = append(slices.Clone(d.comments), c)
	slices.SortFunc(d.comments, func(a, b documents.Comment) int { return a.MessageID.Compare(b.MessageID) })
	t.s.docs[c.DocumentID] = d
	return nil
}

func (t tx) MoveComments(_ context.Context, version int, comments []documents.Comment) error {
	for _, c := range comments {
		d := t.s.docs[c.DocumentID]
		d.comments = slices.Clone(d.comments)
		for i, old := range d.comments {
			if old.MessageID == c.MessageID && old.Version < version {
				d.comments[i].Version, d.comments[i].Range = version, c.Range
			}
		}
		t.s.docs[c.DocumentID] = d
	}
	return nil
}

func (t tx) DeleteComments(_ context.Context, messageIDs []uuid.UUID) error {
	for id, d := range t.s.docs {
		d.comments = slices.DeleteFunc(slices.Clone(d.comments), func(c documents.Comment) bool { return slices.Contains(messageIDs, c.MessageID) })
		t.s.docs[id] = d
	}
	return nil
}
