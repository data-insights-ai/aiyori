// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"encoding/json/jsontext"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/postgres/gen"
)

// Unsaved implements documents.Store.
func (s *Store) Unsaved(ctx context.Context, quietSince time.Time, many, bytes, limit int) ([]uuid.UUID, error) {
	return s.q(ctx).UnsavedDocuments(ctx, gen.UnsavedDocumentsParams{
		QuietSince: quietSince, Many: safecast.IntToInt32(many), Bytes: int64(bytes), RowLimit: safecast.IntToInt32(limit),
	})
}

// MarkSaved implements documents.Store.
func (s *Store) MarkSaved(ctx context.Context, id uuid.UUID, version int) (bool, error) {
	q, err := s.tx(ctx, "MarkSaved")
	if err != nil {
		return false, err
	}
	n, err := q.MarkSaved(ctx, gen.MarkSavedParams{ID: id, Version: safecast.IntToInt32(version)})
	return n > 0, err
}

// InsertVersion implements documents.Store.
func (s *Store) InsertVersion(ctx context.Context, v documents.Version, state documents.State, after int) error {
	q, err := s.tx(ctx, "InsertVersion")
	if err != nil {
		return err
	}
	version := safecast.IntToInt32(v.Version)
	authors, err := q.AuthorsBetween(ctx, gen.AuthorsBetweenParams{DocumentID: v.DocumentID, After: safecast.IntToInt32(after), UpTo: version})
	if err != nil {
		return err
	}
	if authors == nil {
		authors = []uuid.UUID{}
	}
	return q.InsertVersion(ctx, gen.InsertVersionParams{
		DocumentID: v.DocumentID, Version: version, TreeSchema: safecast.IntToInt32(state.Schema), Tree: string(state.Tree), Authors: authors, SavedAt: v.At,
	})
}

// Causes implements documents.Store.
func (s *Store) Causes(ctx context.Context, id uuid.UUID, after, upTo int) ([]documents.Cause, error) {
	rows, err := s.q(ctx).CausesBetween(ctx, gen.CausesBetweenParams{
		DocumentID: id, After: safecast.IntToInt32(after), UpTo: safecast.IntToInt32(upTo),
	})
	out := make([]documents.Cause, len(rows))
	for i, r := range rows {
		out[i] = causeOf(r.WorkflowID, r.RunDepth)
	}
	return out, err
}

// Versions implements documents.Store.
func (s *Store) Versions(ctx context.Context, id uuid.UUID, before, limit int) ([]documents.Version, error) {
	rows, err := s.q(ctx).VersionsBefore(ctx, gen.VersionsBeforeParams{
		DocumentID: id, Before: safecast.IntToInt32(before), RowLimit: safecast.IntToInt32(limit),
	})
	out := make([]documents.Version, len(rows))
	for i, r := range rows {
		out[i] = documents.Version{DocumentID: id, Version: int(r.Version), Authors: r.Authors, At: r.SavedAt}
	}
	return out, err
}

// VersionState implements documents.Store.
func (s *Store) VersionState(ctx context.Context, id uuid.UUID, version int) (documents.Version, documents.State, error) {
	r, err := s.q(ctx).VersionState(ctx, gen.VersionStateParams{DocumentID: id, Version: safecast.IntToInt32(version)})
	if err != nil {
		return documents.Version{}, documents.State{}, mapErr(err)
	}
	return documents.Version{DocumentID: id, Version: int(r.Version), Authors: r.Authors, At: r.SavedAt},
		documents.State{Schema: int(r.TreeSchema), Tree: jsontext.Value(r.Tree)}, nil
}

// Wrote implements documents.Store.
func (s *Store) Wrote(ctx context.Context, id uuid.UUID, after int, text string) (uuid.UUID, error) {
	by, err := s.q(ctx).FirstWithText(ctx, gen.FirstWithTextParams{DocumentID: id, After: safecast.IntToInt32(after), Text: text})
	if err != nil || len(by) == 0 {
		return uuid.UUID{}, err
	}
	return idOf(by[0]), nil
}
