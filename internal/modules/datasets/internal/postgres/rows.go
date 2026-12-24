// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets/internal/postgres/gen"
)

// Rows implements datasets.Store.
func (s *Store) Rows(ctx context.Context, id, before uuid.UUID, limit int) ([]datasets.Row, error) {
	return rowsOf(s.q(ctx).RowsOf(ctx, gen.RowsOfParams{DataSetID: id, Before: idPtr(before), RowLimit: safecast.IntToInt32(limit)}))
}

// CountRows implements datasets.Store.
func (s *Store) CountRows(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]int, error) {
	rows, err := s.q(ctx).CountRowsOf(ctx, list(ids))
	out := make(map[uuid.UUID]int, len(rows))
	for _, r := range rows {
		out[r.DataSetID] = int(r.N)
	}
	return out, err
}

// HasRow implements datasets.Store.
func (s *Store) HasRow(ctx context.Context, rowID uuid.UUID) (bool, error) {
	return s.q(ctx).HasRow(ctx, rowID)
}

// InsertRows implements datasets.Store.
func (s *Store) InsertRows(ctx context.Context, rows []datasets.Row) error {
	q, err := s.tx(ctx, "InsertRows")
	if err != nil {
		return err
	}
	for _, r := range rows {
		cells, err := json.Marshal(r.Cells)
		if err != nil {
			return fmt.Errorf("encode cells: %w", err)
		}
		if err := q.InsertRow(ctx, gen.InsertRowParams{
			ID: r.ID, DataSetID: r.DataSetID, Key: textPtr(r.Key), Cells: cells, WrittenBy: idPtr(r.By), WorkflowID: idPtr(r.WorkflowID), WrittenAt: r.WrittenAt,
		}); err != nil {
			return err
		}
	}
	return nil
}

// RowsOfKeys implements datasets.Store.
func (s *Store) RowsOfKeys(ctx context.Context, id uuid.UUID, keys []string) ([]datasets.Row, error) {
	return rowsOf(s.q(ctx).RowsOfKeys(ctx, gen.RowsOfKeysParams{DataSetID: id, Keys: keys}))
}

// RowsPast implements datasets.Store.
func (s *Store) RowsPast(ctx context.Context, id uuid.UUID, keep, limit int) ([]datasets.Row, error) {
	return rowsOf(s.q(ctx).RowsPast(ctx, gen.RowsPastParams{DataSetID: id, Keep: int64(keep), RowLimit: safecast.IntToInt32(limit)}))
}

// RowsNotBy implements datasets.Store.
func (s *Store) RowsNotBy(ctx context.Context, id, person uuid.UUID, limit int) ([]datasets.Row, error) {
	return rowsOf(s.q(ctx).RowsNotBy(ctx, gen.RowsNotByParams{DataSetID: id, Person: idPtr(person), RowLimit: safecast.IntToInt32(limit)}))
}

// DeleteRows implements datasets.Store.
func (s *Store) DeleteRows(ctx context.Context, ids []uuid.UUID) error {
	q, err := s.tx(ctx, "DeleteRows")
	if err != nil {
		return err
	}
	return q.DeleteRows(ctx, ids)
}

// Keep implements datasets.Store.
func (s *Store) Keep(ctx context.Context, rows []datasets.KeptRow) error {
	q, err := s.tx(ctx, "Keep")
	if err != nil {
		return err
	}
	for _, r := range rows {
		cells, err := json.Marshal(r.Cells)
		if err != nil {
			return fmt.Errorf("encode cells: %w", err)
		}
		if err := q.KeepRow(ctx, gen.KeepRowParams{
			ID: r.ID, DataSetID: r.DataSetID, ChannelID: r.ChannelID, Name: r.Name, Cells: cells, WrittenBy: idPtr(r.By),
			WorkflowID: idPtr(r.WorkflowID), WrittenAt: r.WrittenAt, RemovedAt: r.RemovedAt,
		}); err != nil {
			return err
		}
	}
	return nil
}

// CreatedBy implements datasets.Store.
func (s *Store) CreatedBy(ctx context.Context, person uuid.UUID) ([]datasets.DataSet, error) {
	rows, err := s.q(ctx).DataSetsCreatedBy(ctx, person)
	if err != nil {
		return nil, err
	}
	return each(rows, dataSetOf)
}

// RowsBy implements datasets.Store.
func (s *Store) RowsBy(ctx context.Context, person, after uuid.UUID, limit int) ([]datasets.Row, error) {
	return rowsOf(s.q(ctx).RowsBy(ctx, gen.RowsByParams{Person: person, After: after, RowLimit: safecast.IntToInt32(limit)}))
}

// Forget implements datasets.Store.
func (s *Store) Forget(ctx context.Context, people []uuid.UUID) error {
	q, err := s.tx(ctx, "Forget")
	if err != nil {
		return err
	}
	for _, forget := range []func(context.Context, []uuid.UUID) error{
		q.ForgetCreator, q.ForgetReader, q.ForgetAgreements, q.ForgetAgreed, q.ForgetPolicySetter,
	} {
		if err := forget(ctx, list(people)); err != nil {
			return err
		}
	}
	return nil
}

// ForgetWriters implements datasets.Store.
func (s *Store) ForgetWriters(ctx context.Context, people, held []uuid.UUID) error {
	q, err := s.tx(ctx, "ForgetWriters")
	if err != nil {
		return err
	}
	if err := q.ForgetWriters(ctx, gen.ForgetWritersParams{People: list(people), Held: list(held)}); err != nil {
		return err
	}
	return q.ForgetPendingBy(ctx, gen.ForgetPendingByParams{People: list(people), Held: list(held)})
}

// NamedPeople implements datasets.Store.
func (s *Store) NamedPeople(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	rows, err := s.q(ctx).NamedPeople(ctx, gen.NamedPeopleParams{After: after, RowLimit: safecast.IntToInt32(limit)})
	out := make([]uuid.UUID, len(rows))
	for i, id := range rows {
		out[i] = idOf(id)
	}
	return out, err
}

// Expiring implements datasets.Store.
func (s *Store) Expiring(ctx context.Context, before time.Time, channelID, after uuid.UUID, limit int) ([]datasets.KeptRow, error) {
	rows, err := s.q(ctx).ExpiringRows(ctx, gen.ExpiringRowsParams{
		Before: before, After: after, InChannel: idPtr(channelID), RowLimit: safecast.IntToInt32(limit),
	})
	if err != nil {
		return nil, err
	}
	return each(rows, func(r gen.ExpiringRowsRow) (datasets.KeptRow, error) {
		row, err := rowOf(gen.DatasetsRow{
			ID: r.ID, DataSetID: r.DataSetID, Key: r.Key, Cells: r.Cells, WrittenBy: r.WrittenBy, WorkflowID: r.WorkflowID, WrittenAt: r.WrittenAt,
		})
		return datasets.KeptRow{Row: row, ChannelID: r.ChannelID, Name: r.Name}, err
	})
}

// HeldRows implements datasets.Store.
func (s *Store) HeldRows(ctx context.Context, in datasets.HeldQuery, after uuid.UUID, limit int) ([]datasets.KeptRow, error) {
	rows, err := s.q(ctx).HeldRows(ctx, gen.HeldRowsParams{
		ChannelID: in.ChannelID, After: after, WholeChannel: in.WholeChannel, People: list(in.People), FromAt: timePtr(in.From), ToAt: timePtr(in.To),
		RowLimit: safecast.IntToInt32(limit),
	})
	if err != nil {
		return nil, err
	}
	return each(rows, func(r gen.HeldRowsRow) (datasets.KeptRow, error) {
		row, err := rowOf(gen.DatasetsRow{
			ID: r.ID, DataSetID: r.DataSetID, Cells: r.Cells, WrittenBy: r.WrittenBy, WorkflowID: r.WorkflowID, WrittenAt: r.WrittenAt,
		})
		if r.Waits {
			row.Cells = nil
		}
		return datasets.KeptRow{Row: row, ChannelID: r.ChannelID, Name: r.Name, RemovedAt: timeOf(r.RemovedAt), Waits: r.Waits}, err
	})
}

// HeldChannels implements datasets.Store.
func (s *Store) HeldChannels(ctx context.Context, scope records.HeldScope) ([]uuid.UUID, error) {
	return s.q(ctx).HeldChannels(ctx, gen.HeldChannelsParams{Channels: list(scope.Channels), People: list(scope.Custodians)})
}

// ReleaseKept implements datasets.Store.
func (s *Store) ReleaseKept(ctx context.Context, scope records.HeldScope) error {
	return s.q(ctx).ReleaseKept(ctx, gen.ReleaseKeptParams{Channels: list(scope.Channels), People: list(scope.Custodians)})
}

func rowsOf(rows []gen.DatasetsRow, err error) ([]datasets.Row, error) {
	if err != nil {
		return nil, err
	}
	return each(rows, rowOf)
}

func rowOf(r gen.DatasetsRow) (datasets.Row, error) {
	out := datasets.Row{
		ID: r.ID, DataSetID: r.DataSetID, Key: textOf(r.Key), By: idOf(r.WrittenBy), WorkflowID: idOf(r.WorkflowID), WrittenAt: r.WrittenAt,
	}
	if err := json.Unmarshal(r.Cells, &out.Cells); err != nil {
		return datasets.Row{}, fmt.Errorf("read cells of row %s: %w", r.ID, err)
	}
	return out, nil
}
