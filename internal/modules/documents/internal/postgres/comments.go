// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/postgres/gen"
)

// Comments implements documents.Store.
func (s *Store) Comments(ctx context.Context, id uuid.UUID) ([]documents.Comment, error) {
	rows, err := s.q(ctx).CommentsOf(ctx, id)
	return commentsOf(rows), err
}

// CommentsAmong implements documents.Store.
func (s *Store) CommentsAmong(ctx context.Context, messageIDs []uuid.UUID) ([]documents.Comment, error) {
	rows, err := s.q(ctx).CommentsAmong(ctx, messageIDs)
	return commentsOf(rows), err
}

func commentsOf(rows []gen.DocumentsComment) []documents.Comment {
	out := make([]documents.Comment, len(rows))
	for i, r := range rows {
		out[i] = documents.Comment{
			MessageID: r.MessageID, DocumentID: r.DocumentID, Version: int(r.Version),
			Range: documents.Range{From: int(r.RangeFrom), To: int(r.RangeTo)},
		}
	}
	return out
}

// InsertComment implements documents.Store.
func (s *Store) InsertComment(ctx context.Context, c documents.Comment) error {
	q, err := s.tx(ctx, "InsertComment")
	if err != nil {
		return err
	}
	return q.InsertComment(ctx, gen.InsertCommentParams{
		MessageID: c.MessageID, DocumentID: c.DocumentID, Version: safecast.IntToInt32(c.Version),
		RangeFrom: safecast.IntToInt32(c.Range.From), RangeTo: safecast.IntToInt32(c.Range.To),
	})
}

// MoveComments implements documents.Store.
func (s *Store) MoveComments(ctx context.Context, version int, comments []documents.Comment) error {
	q, err := s.tx(ctx, "MoveComments")
	if err != nil || len(comments) == 0 {
		return err
	}
	in := gen.MoveCommentsParams{Version: safecast.IntToInt32(version)}
	for _, c := range comments {
		in.MessageIds = append(in.MessageIds, c.MessageID)
		in.RangeFroms = append(in.RangeFroms, safecast.IntToInt32(c.Range.From))
		in.RangeTos = append(in.RangeTos, safecast.IntToInt32(c.Range.To))
	}
	return q.MoveComments(ctx, in)
}

// DeleteComments implements documents.Store.
func (s *Store) DeleteComments(ctx context.Context, messageIDs []uuid.UUID) error {
	q, err := s.tx(ctx, "DeleteComments")
	if err != nil {
		return err
	}
	return q.DeleteComments(ctx, messageIDs)
}
