// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/postgres/gen"
)

// LockHolds implements documents.Store.
func (s *Store) LockHolds(ctx context.Context) error {
	q, err := s.tx(ctx, "LockHolds")
	if err != nil {
		return err
	}
	return q.LockHolds(ctx)
}

// OfMessages implements documents.Store.
func (s *Store) OfMessages(ctx context.Context, messageIDs []uuid.UUID) ([]documents.Document, error) {
	rows, err := s.q(ctx).DocumentsOfMessages(ctx, messageIDs)
	out := make([]documents.Document, len(rows))
	for i, r := range rows {
		out[i] = documentOf(gen.DocumentRow(r))
	}
	return out, err
}

// FirstCommit implements documents.Store.
func (s *Store) FirstCommit(ctx context.Context, id uuid.UUID) (int, error) {
	v, err := s.q(ctx).FirstCommit(ctx, id)
	return int(v), err
}

// Expiring implements documents.Store.
func (s *Store) Expiring(ctx context.Context, e records.Expiry, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return s.q(ctx).ExpiringDocuments(ctx, gen.ExpiringDocumentsParams{
		Before: e.Before, ChannelID: idPtr(e.Channel), After: after, RowLimit: safecast.IntToInt32(limit),
	})
}

// Prunable implements documents.Store.
func (s *Store) Prunable(ctx context.Context, c documents.Cut, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return s.q(ctx).PrunableDocuments(ctx, gen.PrunableDocumentsParams{
		CommitsBefore: c.Commits, VersionsBefore: c.Versions, ChannelID: idPtr(c.Channel), After: after, RowLimit: safecast.IntToInt32(limit),
	})
}

// Prune implements documents.Store.
func (s *Store) Prune(ctx context.Context, id uuid.UUID, c documents.Cut) error {
	q, err := s.tx(ctx, "Prune")
	if err != nil {
		return err
	}
	if err := q.PruneCommits(ctx, gen.PruneCommitsParams{DocumentID: id, Before: c.Commits}); err != nil {
		return err
	}
	if err := q.PruneVersions(ctx, gen.PruneVersionsParams{DocumentID: id, Before: c.Versions}); err != nil {
		return err
	}
	if err := q.PruneEdits(ctx, gen.PruneEditsParams{DocumentID: id, Before: c.Versions}); err != nil {
		return err
	}
	if err := q.PruneRemovedEdits(ctx, id); err != nil {
		return err
	}
	if err := q.PruneRejectedText(ctx, id); err != nil {
		return err
	}
	if err := q.PruneSealedEntries(ctx, gen.PruneSealedEntriesParams{DocumentID: id, Before: c.Versions}); err != nil {
		return err
	}
	return q.PruneObjections(ctx, id)
}

// Naming implements documents.Store.
func (s *Store) Naming(ctx context.Context, people, ids []uuid.UUID) ([]uuid.UUID, error) {
	return s.q(ctx).DocumentsNaming(ctx, gen.DocumentsNamingParams{Ids: ids, People: people})
}

// NamingAfter implements documents.Store.
func (s *Store) NamingAfter(ctx context.Context, people []uuid.UUID, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return s.q(ctx).DocumentsNamingAfter(ctx, gen.DocumentsNamingAfterParams{People: people, After: after, RowLimit: safecast.IntToInt32(limit)})
}

// NamedPeople implements documents.Store.
func (s *Store) NamedPeople(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return s.q(ctx).NamedPeople(ctx, gen.NamedPeopleParams{After: after, RowLimit: safecast.IntToInt32(limit)})
}

// ForgetPeople implements documents.Store.
func (s *Store) ForgetPeople(ctx context.Context, id uuid.UUID, people []uuid.UUID) error {
	q, err := s.tx(ctx, "ForgetPeople")
	if err != nil {
		return err
	}
	if err := q.ForgetInDocument(ctx, gen.ForgetInDocumentParams{ID: id, People: people}); err != nil {
		return err
	}
	if err := q.ForgetSenders(ctx, gen.ForgetSendersParams{DocumentID: id, People: people}); err != nil {
		return err
	}
	if err := q.ForgetAuthors(ctx, gen.ForgetAuthorsParams{DocumentID: id, People: people}); err != nil {
		return err
	}
	if err := q.ForgetInEdits(ctx, gen.ForgetInEditsParams{DocumentID: id, People: people}); err != nil {
		return err
	}
	if err := q.ForgetSealers(ctx, gen.ForgetSealersParams{DocumentID: id, People: people}); err != nil {
		return err
	}
	return q.ForgetObjectors(ctx, gen.ForgetObjectorsParams{DocumentID: id, People: people})
}

// ForgetSetters implements documents.Store.
func (s *Store) ForgetSetters(ctx context.Context, people []uuid.UUID) error {
	return s.q(ctx).ForgetSetters(ctx, people)
}

// VersionsBy implements documents.Store.
func (s *Store) VersionsBy(ctx context.Context, person uuid.UUID, after documents.Version, limit int) ([]documents.Version, error) {
	rows, err := s.q(ctx).VersionsBy(ctx, gen.VersionsByParams{
		Person: person, AfterDocument: after.DocumentID, AfterVersion: safecast.IntToInt32(after.Version), RowLimit: safecast.IntToInt32(limit),
	})
	out := make([]documents.Version, len(rows))
	for i, r := range rows {
		out[i] = documents.Version{DocumentID: r.DocumentID, Version: int(r.Version), Authors: r.Authors, At: r.SavedAt}
	}
	return out, err
}

// HeldChannels implements documents.Store.
func (s *Store) HeldChannels(ctx context.Context, channels, people []uuid.UUID, from, to time.Time) ([]uuid.UUID, error) {
	return s.q(ctx).HeldChannels(ctx, gen.HeldChannelsParams{Channels: channels, People: people, FromAt: bound(from), ToAt: bound(to)})
}

// bound is a time as a query's optional bound, NULL for the zero time.
func bound(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
