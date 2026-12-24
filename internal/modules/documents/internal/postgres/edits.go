// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/data-insights-ai/aiyori/internal/chat/foreign"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/postgres/gen"
)

// Edits implements documents.EditStore.
func (s *Store) Edits(ctx context.Context, documentID uuid.UUID) ([]documents.Edit, error) {
	rows, err := s.q(ctx).EditsOf(ctx, documentID)
	return editsOf(rows, err, func(r gen.EditsOfRow) (gen.DocumentsEdit, uuid.UUID) { return r.DocumentsEdit, r.ChannelID })
}

// EditsAfter implements documents.EditStore.
func (s *Store) EditsAfter(ctx context.Context, documentID, after uuid.UUID, limit int) ([]documents.Edit, error) {
	rows, err := s.q(ctx).EditsAfter(ctx, gen.EditsAfterParams{DocumentID: documentID, After: after, RowLimit: safecast.IntToInt32(limit)})
	return editsOf(rows, err, func(r gen.EditsAfterRow) (gen.DocumentsEdit, uuid.UUID) { return r.DocumentsEdit, r.ChannelID })
}

// EditsBy implements documents.EditStore.
func (s *Store) EditsBy(ctx context.Context, person, after uuid.UUID, limit int) ([]documents.Edit, error) {
	rows, err := s.q(ctx).EditsBy(ctx, gen.EditsByParams{Person: person, After: after, RowLimit: safecast.IntToInt32(limit)})
	return editsOf(rows, err, func(r gen.EditsByRow) (gen.DocumentsEdit, uuid.UUID) { return r.DocumentsEdit, r.ChannelID })
}

// editsOf are a query's rows as edits, each with its document's channel.
func editsOf[R any](rows []R, err error, parts func(R) (gen.DocumentsEdit, uuid.UUID)) ([]documents.Edit, error) {
	if err != nil {
		return nil, err
	}
	out := make([]documents.Edit, len(rows))
	for i, r := range rows {
		if out[i], err = editOf(parts(r)); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Edit implements documents.EditStore.
func (s *Store) Edit(ctx context.Context, id uuid.UUID) (documents.Edit, error) {
	r, err := s.q(ctx).EditByID(ctx, id)
	if err != nil {
		return documents.Edit{}, mapErr(err)
	}
	return editOf(r.DocumentsEdit, r.ChannelID)
}

// Suggestions implements documents.EditStore.
func (s *Store) Suggestions(ctx context.Context, channelIDs []uuid.UUID, afterAt time.Time, afterID uuid.UUID, limit int) ([]documents.Edit, error) {
	rows, err := s.q(ctx).SuggestionsIn(ctx, gen.SuggestionsInParams{
		ChannelIds: channelIDs, AfterAt: afterAt, AfterID: afterID, RowLimit: safecast.IntToInt32(limit),
	})
	return editsOf(rows, err, func(r gen.SuggestionsInRow) (gen.DocumentsEdit, uuid.UUID) { return r.DocumentsEdit, r.ChannelID })
}

// InsertEdit implements documents.EditStore.
func (s *Store) InsertEdit(ctx context.Context, e documents.Edit) error {
	q, err := s.tx(ctx, "InsertEdit")
	if err != nil {
		return err
	}
	if err := q.FreeEditID(ctx, e.ID); err != nil {
		return err
	}
	found, err := foundJSON(e.Foreign)
	if err != nil {
		return err
	}
	froms, tos := placesOf(e)
	n, err := q.InsertEdit(ctx, gen.InsertEditParams{
		ID: e.ID, DocumentID: e.DocumentID, Suggested: e.Suggested, Version: safecast.IntToInt32(e.Version), Changes: string(e.Text),
		RangeFroms: froms, RangeTos: tos, EditedBy: idPtr(e.By), ForPerson: idPtr(e.For), AcceptedBy: idPtr(e.AcceptedBy),
		RunID: idPtr(e.RunID), WorkflowID: idPtr(e.Cause.WorkflowID),
		RunDepth:     pgtype.Int4{Int32: safecast.IntToInt32(e.Cause.RunDepth), Valid: e.Cause.WorkflowID != uuid.UUID{}},
		ForeignInput: found, CreatedAt: e.At,
	})
	if err == nil && n == 0 {
		return documents.ErrTaken
	}
	return err
}

// RejectEdit implements documents.EditStore.
func (s *Store) RejectEdit(ctx context.Context, id uuid.UUID, keepText bool) error {
	q, err := s.tx(ctx, "RejectEdit")
	if err != nil {
		return err
	}
	n, err := q.RejectEdit(ctx, gen.RejectEditParams{ID: id, KeepText: keepText})
	if err == nil && n == 0 {
		return documents.ErrNotFound
	}
	return err
}

// SuggestedIn implements documents.EditStore.
func (s *Store) SuggestedIn(ctx context.Context, documentID uuid.UUID) (n, bytes int, err error) {
	r, err := s.q(ctx).SuggestedIn(ctx, documentID)
	return int(r.Suggestions), int(r.Bytes), err
}

// AcceptEdit implements documents.EditStore.
func (s *Store) AcceptEdit(ctx context.Context, e documents.Edit) error {
	q, err := s.tx(ctx, "AcceptEdit")
	if err != nil {
		return err
	}
	froms, tos := placesOf(e)
	n, err := q.AcceptEdit(ctx, gen.AcceptEditParams{
		ID: e.ID, AcceptedBy: idPtr(e.AcceptedBy), Version: safecast.IntToInt32(e.Version), Changes: string(e.Text), RangeFroms: froms, RangeTos: tos,
	})
	if err == nil && n == 0 {
		return documents.ErrNotFound
	}
	return err
}

// MoveEdits implements documents.EditStore.
func (s *Store) MoveEdits(ctx context.Context, version int, edits []documents.Edit) error {
	q, err := s.tx(ctx, "MoveEdits")
	if err != nil {
		return err
	}
	for _, e := range edits {
		froms, tos := placesOf(e)
		if err := q.MoveEdit(ctx, gen.MoveEditParams{ID: e.ID, Version: safecast.IntToInt32(version), RangeFroms: froms, RangeTos: tos}); err != nil {
			return err
		}
	}
	return nil
}

// DeleteEdits implements documents.EditStore.
func (s *Store) DeleteEdits(ctx context.Context, ids []uuid.UUID, held bool) (int, error) {
	q, err := s.tx(ctx, "DeleteEdits")
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	remove := q.DeleteEdits
	if held {
		remove = q.HideEdits
	}
	n, err := remove(ctx, ids)
	return int(n), err
}

// EditsOver implements documents.EditStore.
func (s *Store) EditsOver(ctx context.Context, documentID uuid.UUID, keep, bytes int) ([]uuid.UUID, error) {
	return s.q(ctx).EditsOver(ctx, gen.EditsOverParams{DocumentID: documentID, Keep: safecast.IntToInt32(keep), MostBytes: int64(bytes)})
}

// LastEdit implements documents.EditStore.
func (s *Store) LastEdit(ctx context.Context, documentID uuid.UUID) (time.Time, error) {
	at, err := s.q(ctx).LastEdit(ctx, documentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, nil
	}
	return at, err
}

func placesOf(e documents.Edit) (froms, tos []int32) {
	froms, tos = make([]int32, len(e.Places)), make([]int32, len(e.Places))
	for i, r := range e.Places {
		froms[i], tos[i] = safecast.IntToInt32(r.From), safecast.IntToInt32(r.To)
	}
	return froms, tos
}

func editOf(r gen.DocumentsEdit, channelID uuid.UUID) (documents.Edit, error) {
	e := documents.Edit{
		ID: r.ID, DocumentID: r.DocumentID, ChannelID: channelID, Suggested: r.Suggested, Rejected: r.Rejected, Removed: r.Removed,
		By: idOf(r.EditedBy), For: idOf(r.ForPerson), AcceptedBy: idOf(r.AcceptedBy), RunID: idOf(r.RunID), Cause: causeOf(r.WorkflowID, r.RunDepth), At: r.CreatedAt,
		Version: int(r.Version), Text: jsontext.Value(r.Changes), Places: make([]documents.Range, len(r.RangeFroms)),
	}
	if len(r.RangeTos) != len(r.RangeFroms) {
		return documents.Edit{}, errors.New("documents/postgres: an edit's places have no pairs")
	}
	for i := range r.RangeFroms {
		e.Places[i] = documents.Range{From: int(r.RangeFroms[i]), To: int(r.RangeTos[i])}
	}
	if r.ForeignInput == nil {
		return e, nil
	}
	if err := json.Unmarshal([]byte(*r.ForeignInput), &e.Foreign); err != nil {
		return documents.Edit{}, fmt.Errorf("documents/postgres: read an edit's foreign input: %w", err)
	}
	return e, nil
}

// foundJSON is foreign input as the column keeps it, nil for none.
func foundJSON(found []foreign.Found) (*string, error) {
	if len(found) == 0 {
		return nil, nil
	}
	raw, err := json.Marshal(found)
	if err != nil {
		return nil, fmt.Errorf("documents/postgres: write an edit's foreign input: %w", err)
	}
	return new(string(raw)), nil
}
