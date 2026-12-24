// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasetstest

import (
	"context"
	"errors"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
)

// Rows implements datasets.Store.
func (s *Store) Rows(ctx context.Context, id, before uuid.UUID, limit int) ([]datasets.Row, error) {
	defer s.lock(ctx)()
	out := s.newest(id, before)
	return out[:min(limit, len(out))], nil
}

func (s *Store) newest(id, before uuid.UUID) []datasets.Row {
	out := byID(s.rows, func(r datasets.Row) bool { return r.DataSetID == id && isBefore(r.ID, before) })
	slices.Reverse(out)
	return out
}

// CountRows implements datasets.Store.
func (s *Store) CountRows(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]int, error) {
	defer s.lock(ctx)()
	out := map[uuid.UUID]int{}
	for _, r := range s.rows {
		if slices.Contains(ids, r.DataSetID) {
			out[r.DataSetID]++
		}
	}
	return out, nil
}

// HasRow implements datasets.Store.
func (s *Store) HasRow(ctx context.Context, rowID uuid.UUID) (bool, error) {
	defer s.lock(ctx)()
	_, ok := s.rows[rowID]
	return ok, nil
}

// InsertRows implements datasets.Store.
func (s *Store) InsertRows(ctx context.Context, rows []datasets.Row) error {
	if err := s.inTx(ctx); err != nil {
		return err
	}
	for _, r := range rows {
		for _, o := range s.rows {
			if o.ID == r.ID || r.Key != "" && o.DataSetID == r.DataSetID && o.Key == r.Key {
				return errors.New("datasetstest: a row of this id or key is there")
			}
		}
		s.rows[r.ID] = r
	}
	return nil
}

// RowsOfKeys implements datasets.Store.
func (s *Store) RowsOfKeys(ctx context.Context, id uuid.UUID, keys []string) ([]datasets.Row, error) {
	defer s.lock(ctx)()
	return byID(s.rows, func(r datasets.Row) bool { return r.DataSetID == id && r.Key != "" && slices.Contains(keys, r.Key) }), nil
}

// RowsPast implements datasets.Store.
func (s *Store) RowsPast(ctx context.Context, id uuid.UUID, keep, limit int) ([]datasets.Row, error) {
	defer s.lock(ctx)()
	out := s.newest(id, uuid.UUID{})
	out = out[min(keep, len(out)):]
	return out[:min(limit, len(out))], nil
}

// RowsNotBy implements datasets.Store.
func (s *Store) RowsNotBy(ctx context.Context, id, person uuid.UUID, limit int) ([]datasets.Row, error) {
	defer s.lock(ctx)()
	out := byID(s.rows, func(r datasets.Row) bool { return r.DataSetID == id && (person == uuid.UUID{} || r.By != person) })
	return out[:min(limit, len(out))], nil
}

// DeleteRows implements datasets.Store.
func (s *Store) DeleteRows(ctx context.Context, ids []uuid.UUID) error {
	if err := s.inTx(ctx); err != nil {
		return err
	}
	for _, id := range ids {
		delete(s.rows, id)
	}
	return nil
}

// Keep implements datasets.Store.
func (s *Store) Keep(ctx context.Context, rows []datasets.KeptRow) error {
	if err := s.inTx(ctx); err != nil {
		return err
	}
	for _, r := range rows {
		r.Key = ""
		s.kept[r.ID] = r
	}
	return nil
}

// RowsBy implements datasets.Store.
func (s *Store) RowsBy(ctx context.Context, person, after uuid.UUID, limit int) ([]datasets.Row, error) {
	defer s.lock(ctx)()
	out := byID(s.rows, func(r datasets.Row) bool { return r.By == person && r.ID.Compare(after) > 0 })
	return out[:min(limit, len(out))], nil
}

// ForgetWriters implements datasets.Store.
func (s *Store) ForgetWriters(ctx context.Context, people, held []uuid.UUID) error {
	defer s.lock(ctx)()
	for id, r := range s.rows {
		if slices.Contains(people, r.By) && !slices.Contains(held, s.sets[r.DataSetID].ChannelID) {
			r.By = uuid.UUID{}
			s.rows[id] = r
		}
	}
	for k, f := range s.fillers {
		if f.Pending != nil && slices.Contains(people, f.Pending.By) && !slices.Contains(held, s.sets[k.dataSet].ChannelID) {
			p := *f.Pending
			p.By = uuid.UUID{}
			f.Pending = &p
			s.fillers[k] = f
		}
	}
	return nil
}

// Expiring implements datasets.Store.
func (s *Store) Expiring(ctx context.Context, before time.Time, channelID, after uuid.UUID, limit int) ([]datasets.KeptRow, error) {
	defer s.lock(ctx)()
	var out []datasets.KeptRow
	for _, r := range byID(s.rows, func(r datasets.Row) bool { return r.WrittenAt.Before(before) && r.ID.Compare(after) > 0 }) {
		if d := s.sets[r.DataSetID]; channelID == (uuid.UUID{}) || d.ChannelID == channelID {
			out = append(out, datasets.KeptRow{Row: r, ChannelID: d.ChannelID, Name: d.Name})
		}
	}
	return out[:min(limit, len(out))], nil
}

// HeldRows implements datasets.Store.
func (s *Store) HeldRows(ctx context.Context, q datasets.HeldQuery, after uuid.UUID, limit int) ([]datasets.KeptRow, error) {
	defer s.lock(ctx)()
	out := slices.DeleteFunc(s.all(), func(r datasets.KeptRow) bool {
		covered := q.WholeChannel || r.By != uuid.UUID{} && slices.Contains(q.People, r.By)
		return r.ChannelID != q.ChannelID || !covered || r.ID.Compare(after) <= 0 ||
			!q.From.IsZero() && r.WrittenAt.Before(q.From) || !q.To.IsZero() && !r.WrittenAt.Before(q.To)
	})
	for i := range out {
		out[i].Key = ""
	}
	slices.SortFunc(out, func(a, b datasets.KeptRow) int { return a.ID.Compare(b.ID) })
	return out[:min(limit, len(out))], nil
}
