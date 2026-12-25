// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/postgres/gen"
)

// InsertSealed implements documents.Store.
func (s *Store) InsertSealed(ctx context.Context, first documents.Entry, epoch int64) error {
	q, err := s.tx(ctx, "InsertSealed")
	if err != nil {
		return err
	}
	err = q.InsertSealed(ctx, gen.InsertSealedParams{
		DocumentID: first.DocumentID, SnapshotVersion: safecast.IntToInt32(first.Version), SnapshotEpoch: epoch, SnapshotAt: first.At,
	})
	if err != nil {
		return err
	}
	stored, err := s.AppendSealed(ctx, first, epoch)
	if err == nil && !stored {
		return documents.ErrConflict
	}
	return err
}

// AppendSealed implements documents.Store.
func (s *Store) AppendSealed(ctx context.Context, e documents.Entry, epoch int64) (bool, error) {
	q, err := s.tx(ctx, "AppendSealed")
	if err != nil {
		return false, err
	}
	version := safecast.IntToInt32(e.Version)
	n, err := q.AdvanceSealed(ctx, gen.AdvanceSealedParams{
		ID: e.DocumentID, Version: version, Changes: e.Kind != documents.EntrySnapshot, SentBy: idPtr(e.By), SentAt: e.At,
	})
	if err != nil || n == 0 {
		return false, err
	}
	err = q.InsertSealedEntry(ctx, gen.InsertSealedEntryParams{
		DocumentID: e.DocumentID, Version: version, Kind: string(e.Kind), Ref: e.Ref, Sealed: e.Sealed, SentBy: idPtr(e.By), SentAt: e.At,
	})
	if err != nil {
		return false, err
	}
	switch e.Kind {
	case documents.EntrySnapshot:
		err = q.TakeSnapshot(ctx, gen.TakeSnapshotParams{DocumentID: e.DocumentID, Version: version, Epoch: epoch, SentAt: e.At})
	case documents.EntrySettling:
		err = q.Settle(ctx, e.DocumentID)
	}
	return true, err
}

// InsertObjection implements documents.Store.
func (s *Store) InsertObjection(ctx context.Context, e documents.Entry) (bool, error) {
	q, err := s.tx(ctx, "InsertObjection")
	if err != nil {
		return false, err
	}
	n, err := q.InsertObjection(ctx, gen.InsertObjectionParams{
		DocumentID: e.DocumentID, Ref: e.Ref, Version: safecast.IntToInt32(e.Version), Sealed: e.Sealed, SentBy: idPtr(e.By), SentAt: e.At,
	})
	return n > 0, err
}

// Sealings implements documents.Store.
func (s *Store) Sealings(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]documents.Sealing, error) {
	rows, err := s.q(ctx).SealedOf(ctx, ids)
	out := make(map[uuid.UUID]documents.Sealing, len(rows))
	for _, r := range rows {
		out[r.DocumentID] = documents.Sealing{
			Snapshot: int(r.SnapshotVersion), Epoch: r.SnapshotEpoch, Settled: r.Settled, Contested: r.Contested, Due: r.Due,
		}
	}
	return out, err
}

// SealedByRef implements documents.Store.
func (s *Store) SealedByRef(ctx context.Context, id, ref uuid.UUID) (documents.Entry, error) {
	rows, err := s.q(ctx).SealedByRef(ctx, gen.SealedByRefParams{DocumentID: id, Ref: ref})
	if err != nil {
		return documents.Entry{}, err
	}
	if len(rows) == 0 {
		return documents.Entry{}, documents.ErrNotFound
	}
	return entryOf(gen.DocumentsSealedEntry(rows[0])), nil
}

// SealedAfter implements documents.Store.
func (s *Store) SealedAfter(ctx context.Context, id uuid.UUID, after, limit, bytes int) ([]documents.Entry, error) {
	rows, err := s.q(ctx).SealedAfter(ctx, gen.SealedAfterParams{
		DocumentID: id, After: safecast.IntToInt32(after), RowLimit: safecast.IntToInt32(limit), MaxBytes: int64(bytes),
	})
	// Retention removes the oldest: a list that starts later has a gap.
	if err != nil || len(rows) == 0 || int(rows[0].Version) != after+1 {
		return nil, err
	}
	out := make([]documents.Entry, len(rows))
	for i, r := range rows {
		out[i] = entryOf(r)
	}
	return out, nil
}

// Objections implements documents.Store.
func (s *Store) Objections(ctx context.Context, id uuid.UUID, version int, after uuid.UUID, limit, bytes int) ([]documents.Entry, error) {
	rows, err := s.q(ctx).ObjectionsTo(ctx, gen.ObjectionsToParams{
		DocumentID: id, Version: safecast.IntToInt32(version), After: after, RowLimit: safecast.IntToInt32(limit), MaxBytes: int64(bytes),
	})
	out := make([]documents.Entry, len(rows))
	for i, r := range rows {
		out[i] = documents.Entry{
			DocumentID: r.DocumentID, Version: int(r.Version), Kind: documents.EntryObjection, Ref: r.Ref, Sealed: r.Sealed,
			By: idOf(r.SentBy), At: r.SentAt,
		}
	}
	return out, err
}

// Snapshots implements documents.Store.
func (s *Store) Snapshots(ctx context.Context, id uuid.UUID, before, limit int) ([]documents.Version, error) {
	rows, err := s.q(ctx).SnapshotsBefore(ctx, gen.SnapshotsBeforeParams{
		DocumentID: id, Before: safecast.IntToInt32(before), RowLimit: safecast.IntToInt32(limit),
	})
	out := make([]documents.Version, len(rows))
	for i, r := range rows {
		out[i] = documents.Version{DocumentID: id, Version: int(r.Version), At: r.SentAt}
		if r.SentBy != nil {
			out[i].Authors = []uuid.UUID{*r.SentBy}
		}
	}
	return out, err
}

// MarkDue implements documents.Store.
func (s *Store) MarkDue(ctx context.Context, channelID uuid.UUID, before time.Time) ([]documents.Document, error) {
	q, err := s.tx(ctx, "MarkDue")
	if err != nil {
		return nil, err
	}
	rows, err := q.MarkSnapshotsDue(ctx, gen.MarkSnapshotsDueParams{Before: before, ChannelID: idPtr(channelID)})
	out := make([]documents.Document, len(rows))
	for i, r := range rows {
		out[i] = documentOf(gen.DocumentRow(r))
	}
	return out, err
}

// SealedBy implements documents.Store.
func (s *Store) SealedBy(ctx context.Context, person uuid.UUID, after documents.Entry, limit int) ([]documents.Entry, error) {
	rows, err := s.q(ctx).SealedBy(ctx, gen.SealedByParams{
		Person: person, AfterDocument: after.DocumentID, AfterRef: after.Ref, RowLimit: safecast.IntToInt32(limit),
	})
	out := make([]documents.Entry, len(rows))
	for i, r := range rows {
		out[i] = entryOf(gen.DocumentsSealedEntry(r))
	}
	return out, err
}

// SealedHistory implements documents.Store.
func (s *Store) SealedHistory(ctx context.Context, id uuid.UUID, after documents.Entry, limit int) ([]documents.Entry, error) {
	rows, err := s.q(ctx).SealedHistory(ctx, gen.SealedHistoryParams{
		DocumentID: id, AfterVersion: safecast.IntToInt32(after.Version), AfterRef: after.Ref, RowLimit: safecast.IntToInt32(limit),
	})
	out := make([]documents.Entry, len(rows))
	for i, r := range rows {
		out[i] = entryOf(gen.DocumentsSealedEntry(r))
	}
	return out, err
}

func entryOf(r gen.DocumentsSealedEntry) documents.Entry {
	return documents.Entry{
		DocumentID: r.DocumentID, Version: int(r.Version), Kind: documents.EntryKind(r.Kind), Ref: r.Ref, Sealed: r.Sealed,
		By: idOf(r.SentBy), At: r.SentAt,
	}
}
