// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documentstest

import (
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

func holdsComments(t *testing.T, s documents.Store) {
	ctx, d := t.Context(), document(uuid.NewV7(), uuid.NewV7())
	if err := insert(ctx, t, s, d, 5); err != nil {
		t.Fatal(err)
	}
	comment := func(version, from, to int) documents.Comment {
		return documents.Comment{MessageID: uuid.NewV7(), DocumentID: d.ID, Version: version, Range: documents.Range{From: from, To: to}}
	}
	first, second := comment(1, 2, 5), comment(3, 7, 9)
	stored := func(want ...documents.Comment) {
		t.Helper()
		got, err := s.Comments(ctx, d.ID)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("comments: %+v %v, want %+v", got, err, want)
		}
	}
	err := s.InTx(ctx, func(ctx context.Context, tx documents.Store) error {
		if err := tx.InsertComment(ctx, second); err != nil {
			return err
		}
		return tx.InsertComment(ctx, first)
	})
	if err != nil {
		t.Fatal(err)
	}
	stored(first, second)

	first.Range, second.Range = documents.Range{From: 4, To: 4}, documents.Range{From: 0, To: 1}
	err = s.InTx(ctx, func(ctx context.Context, tx documents.Store) error {
		if err := tx.MoveComments(ctx, 3, nil); err != nil {
			return err
		}
		return tx.MoveComments(ctx, 3, []documents.Comment{first, second})
	})
	if err != nil {
		t.Fatal(err)
	}
	// The second is at that version already.
	first.Version, second.Range = 3, documents.Range{From: 7, To: 9}
	stored(first, second)

	among, err := s.CommentsAmong(ctx, []uuid.UUID{first.MessageID, d.MessageID})
	if err != nil || !slices.Equal(among, []documents.Comment{first}) {
		t.Errorf("comments among messages: %+v %v", among, err)
	}
	if err := s.DeleteComments(ctx, []uuid.UUID{first.MessageID}); err == nil {
		t.Error("deleted outside a transaction")
	}
	err = s.InTx(ctx, func(ctx context.Context, tx documents.Store) error {
		return tx.DeleteComments(ctx, []uuid.UUID{first.MessageID, uuid.NewV7()})
	})
	if err != nil {
		t.Fatal(err)
	}
	stored(second)
}
