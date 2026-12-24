// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasets

import (
	"context"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// Rows pages through a data set's rows, the last written first, for who
// may read them. For AudienceOwn it calls the tool for the caller.
func (s *Service) Rows(ctx context.Context, id, before uuid.UUID, limit int) (chat.Page[Row], error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return chat.Page[Row]{}, err
	}
	d, _, err := s.inChannel(ctx, id)
	if err != nil {
		return chat.Page[Row]{}, err
	}
	if d.Audience == AudienceOwn {
		rows, err := s.callSource(ctx, p, d)
		return chat.Page[Row]{Items: rows}, err
	}
	ok, err := s.chosen(ctx, p.UserID, d)
	if err != nil {
		return chat.Page[Row]{}, err
	}
	if !ok {
		return chat.Page[Row]{}, ErrForbidden
	}
	limit = paging.Limit(limit)
	rows, err := s.store.Rows(ctx, id, before, limit+1)
	if err != nil || len(rows) <= limit {
		return chat.Page[Row]{Items: rows}, err
	}
	return chat.Page[Row]{Items: rows[:limit], Next: rows[limit-1].ID}, nil
}

// Write writes rows as the caller, who may post in the channel and read
// the rows.
func (s *Service) Write(ctx context.Context, id uuid.UUID, raw []map[string]any) (time.Time, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return time.Time{}, err
	}
	d, err := s.fillable(ctx, p, id)
	if err != nil {
		return time.Time{}, err
	}
	rows, err := d.rowsOf(raw, Row{By: p.UserID, WrittenAt: s.now()})
	if err != nil {
		return time.Time{}, err
	}
	return rows[0].WrittenAt, s.write(ctx, d, rows, nil)
}

// fillable is a data set p may write into: who may post in its channel and
// read its rows, which AudienceOwn does not keep.
func (s *Service) fillable(ctx context.Context, p identity.Principal, id uuid.UUID) (DataSet, error) {
	d, _, err := s.inChannel(ctx, id)
	if err != nil {
		return DataSet{}, err
	}
	if err := s.takesRows(ctx, p, d); err != nil {
		return DataSet{}, err
	}
	_, err = s.writable(ctx, d.ChannelID)
	return d, err
}

// takesRows refuses rows of p, who may write in the channel, in a data set
// whose rows they do not read or that keeps none.
func (s *Service) takesRows(ctx context.Context, p identity.Principal, d DataSet) error {
	ok, err := s.chosen(ctx, p.UserID, d)
	if err != nil {
		return err
	}
	if !ok {
		return ErrForbidden
	}
	if d.Audience == AudienceOwn {
		return fmt.Errorf("%w: a data set of the setting own keeps no rows", ErrConflict)
	}
	return nil
}

// rowsOf are the rows raw gives, each like model. Of two with the same key
// the later one counts.
func (d DataSet) rowsOf(raw []map[string]any, model Row) ([]Row, error) {
	if len(raw) == 0 || len(raw) > MaxRowsPerWrite {
		return nil, fmt.Errorf("%w: rows: 1 to %d", ErrInvalidInput, MaxRowsPerWrite)
	}
	var out []Row
	for _, cells := range raw {
		r := model
		var err error
		if r.Cells, err = d.cellsOf(cells); err != nil {
			return nil, err
		}
		r.DataSetID, r.Key = d.ID, d.keyOf(r.Cells)
		if r.Key != "" {
			out = slices.DeleteFunc(out, func(o Row) bool { return o.Key == r.Key })
		}
		out = append(out, r)
	}
	for i := range out {
		out[i].ID = uuid.NewV7()
	}
	return out, nil
}

// write stores rows read for d as it was: ErrStale when its settings
// changed since, so nobody new reads what was checked for fewer. allowed,
// when it is not nil, decides inside the transaction whether they are
// written.
func (s *Service) write(ctx context.Context, d DataSet, rows []Row, allowed func(context.Context, Store, DataSet) (bool, error)) error {
	pol, err := s.effective(ctx)
	if err != nil {
		return err
	}
	return s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := tx.LockHolds(ctx); err != nil {
			return err
		}
		now, err := tx.Lock(ctx, d.ID)
		if err != nil {
			return err
		}
		if now.Version != d.Version {
			return ErrStale
		}
		if allowed != nil {
			ok, err := allowed(ctx, tx, now)
			if err != nil || !ok {
				return err
			}
		}
		if err := now.count(rows[0].WrittenAt, pol.Limits.WritesPerMinute); err != nil {
			return err
		}
		if err := s.replace(ctx, tx, now, rows, pol.Limits.Rows); err != nil {
			return err
		}
		if err := tx.MarkWritten(ctx, now); err != nil {
			return err
		}
		return tx.Emit(ctx, now.event())
	})
}

// count adds a write at a time to the current minute's.
func (d *DataSet) count(at time.Time, limit int) error {
	minute := at.UTC().Truncate(time.Minute)
	if !d.Minute.Equal(minute) {
		d.Minute, d.Writes = minute, 0
	}
	if d.Writes >= limit {
		return fmt.Errorf("%w: at most %d writes a minute", ErrTooMany, limit)
	}
	d.Writes++
	d.WrittenAt = at
	return nil
}

// replace stores rows, those of the same keys and the oldest past keep
// making room.
func (s *Service) replace(ctx context.Context, tx Store, d DataSet, rows []Row, keep int) error {
	if d.Key != "" {
		keys := make([]string, len(rows))
		for i, r := range rows {
			keys[i] = r.Key
		}
		old, err := tx.RowsOfKeys(ctx, d.ID, keys)
		if err != nil {
			return err
		}
		if err := s.remove(ctx, tx, d, old); err != nil {
			return err
		}
	}
	if err := tx.InsertRows(ctx, rows); err != nil {
		return err
	}
	_, err := s.removeEach(ctx, tx, d, func(limit int) ([]Row, error) { return tx.RowsPast(ctx, d.ID, keep, limit) })
	return err
}

// removeBatch is how many rows removeEach holds in memory at once.
const removeBatch = 500

// removeEach removes the rows next finds, up to a limit at a time, until
// there are none; it returns how many went.
func (s *Service) removeEach(ctx context.Context, tx Store, d DataSet, next func(limit int) ([]Row, error)) (int, error) {
	for n := 0; ; {
		rows, err := next(removeBatch)
		if err != nil {
			return n, err
		}
		if err := s.remove(ctx, tx, d, rows); err != nil {
			return n, err
		}
		n += len(rows)
		if len(rows) < removeBatch {
			return n, nil
		}
	}
}

// remove deletes rows of d, keeping for a legal hold those it covers.
func (s *Service) remove(ctx context.Context, tx Store, d DataSet, rows []Row) error {
	if len(rows) == 0 {
		return nil
	}
	if err := s.keep(ctx, tx, d, rows); err != nil {
		return err
	}
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	return tx.DeleteRows(ctx, ids)
}
