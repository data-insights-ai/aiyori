// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package holdstest

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/holds"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/export"
)

var _ export.Store = (*Exports)(nil)

var _ holds.Store = (*Store)(nil)

// InTx implements export.Store.
func (s *Exports) InTx(ctx context.Context, fn func(context.Context, export.Store) error) error {
	s.s.mu.Lock()
	defer s.s.mu.Unlock()
	saved := s.s.clone()
	if err := fn(ctx, &Exports{s: s.s, inTx: true}); err != nil {
		s.s.restore(saved)
		return err
	}
	return nil
}

// Hold implements export.Store.
func (s *Exports) Hold(_ context.Context, id uuid.UUID) (holds.Hold, error) {
	defer s.s.lock(s.inTx)()
	return s.s.hold(id)
}

// InsertExport implements export.Store: an export of a hold, kept as
// asked, as the table's foreign key and defaults make it; its job
// finishes it (SaveExport).
func (s *Exports) InsertExport(_ context.Context, e export.Export) error {
	defer s.s.lock(s.inTx)()
	if _, ok := s.s.holds[e.HoldID]; !ok {
		return errors.New("holdstest: an export of no hold")
	}
	s.s.exports[e.ID] = export.Export{ID: e.ID, HoldID: e.HoldID, State: e.State, RequestedBy: e.RequestedBy, RequestedAt: e.RequestedAt}
	return nil
}

// Export implements export.Store.
func (s *Exports) Export(_ context.Context, id uuid.UUID) (export.Export, error) {
	defer s.s.lock(s.inTx)()
	e, ok := s.s.exports[id]
	if !ok {
		return export.Export{}, holds.ErrNotFound
	}
	return e, nil
}

// ExportForUpdate implements export.Store: in a transaction only, which
// already runs alone.
func (s *Exports) ExportForUpdate(ctx context.Context, id uuid.UUID) (export.Export, error) {
	if !s.inTx {
		return export.Export{}, moduletest.ErrOutsideTx
	}
	return s.Export(ctx, id)
}

// ExportsOf implements export.Store.
func (s *Exports) ExportsOf(_ context.Context, holdID uuid.UUID, limit int) ([]export.Export, error) {
	defer s.s.lock(s.inTx)()
	var out []export.Export
	for _, id := range slices.SortedFunc(maps.Keys(s.s.exports), uuid.UUID.Compare) {
		if e := s.s.exports[id]; e.HoldID == holdID {
			out = append(out, e)
		}
	}
	slices.Reverse(out)
	return out[:min(limit, maxPage, len(out))], nil
}

// SaveExport implements export.Store: it changes what the job and the
// download change of an export there is; the hold and the request stay.
func (s *Exports) SaveExport(_ context.Context, e export.Export) error {
	defer s.s.lock(s.inTx)()
	cur, ok := s.s.exports[e.ID]
	if !ok {
		return nil
	}
	e.HoldID, e.RequestedBy, e.RequestedAt = cur.HoldID, cur.RequestedBy, cur.RequestedAt
	s.s.exports[e.ID] = e
	return nil
}

// Stale implements export.Store; a time not set is never before the cut,
// as NULL compares in the query.
func (s *Exports) Stale(_ context.Context, before time.Time) ([]export.Export, error) {
	defer s.s.lock(s.inTx)()
	earlier := func(t time.Time) bool { return !t.IsZero() && t.Before(before) }
	var out []export.Export
	for _, id := range slices.SortedFunc(maps.Keys(s.s.exports), uuid.UUID.Compare) {
		e := s.s.exports[id]
		switch {
		case e.State == export.StateReady && earlier(e.FinishedAt),
			(e.State == export.StateQueued || e.State == export.StateRunning) && earlier(progressed(e)),
			e.State == export.StateDownloaded && e.Parts > 0 && earlier(e.DownloadedAt),
			(e.State == export.StateExpired || e.State == export.StateFailed) && e.Parts > 0:
			out = append(out, e)
		}
	}
	return out, nil
}

// progressed is when the export saved its last step, or was asked for.
func progressed(e export.Export) time.Time {
	if e.ProgressedAt.IsZero() {
		return e.RequestedAt
	}
	return e.ProgressedAt
}

// Stalled implements export.Store.
func (s *Exports) Stalled(_ context.Context, before time.Time) ([]uuid.UUID, error) {
	defer s.s.lock(s.inTx)()
	out := []uuid.UUID{}
	for _, id := range slices.SortedFunc(maps.Keys(s.s.exports), uuid.UUID.Compare) {
		e := s.s.exports[id]
		if (e.State == export.StateQueued || e.State == export.StateRunning) && progressed(e).Before(before) {
			out = append(out, id)
		}
	}
	return out, nil
}

// Enqueue implements export.Store: in a transaction only, as River
// inserts a job.
func (s *Exports) Enqueue(_ context.Context, id uuid.UUID) error {
	if !s.inTx {
		return moduletest.ErrOutsideTx
	}
	s.s.jobs = append(s.s.jobs, id)
	return nil
}

// Changed implements export.Store: in a transaction only, as the outbox
// writes.
func (s *Exports) Changed(_ context.Context, holdID uuid.UUID, _ []uuid.UUID) error {
	if !s.inTx {
		return moduletest.ErrOutsideTx
	}
	s.s.events = append(s.s.events, holdID)
	return nil
}

// ForgetActor implements export.Store.
func (s *Exports) ForgetActor(_ context.Context, person uuid.UUID) error {
	defer s.s.lock(s.inTx)()
	for id, e := range s.s.exports {
		if e.RequestedBy == person {
			e.RequestedBy = uuid.UUID{}
		}
		if e.DownloadedBy == person {
			e.DownloadedBy = uuid.UUID{}
		}
		s.s.exports[id] = e
	}
	return nil
}
