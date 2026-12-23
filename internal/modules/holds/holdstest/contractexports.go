// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package holdstest

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/holds"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/export"
)

// ExportsContract is what every export.Store holds: this package's fake
// in its unit test and the postgres store in its integration test, so
// the fake cannot drift from the real store. open returns an empty
// export store and the holds.Store on the same data, which makes the
// holds an export needs.
func ExportsContract(t *testing.T, open func(t *testing.T) (export.Store, holds.Store)) {
	t.Run("an export of a hold, kept as asked, finished by a save", func(t *testing.T) { exportKept(t, open) })
	t.Run("a hold's exports, newest first", func(t *testing.T) { exportsListed(t, open) })
	t.Run("stale: long ready or unfinished, and files left", func(t *testing.T) { stale(t, open) })
	t.Run("a forgotten actor", func(t *testing.T) { exportForgotten(t, open) })
	t.Run("the lock, jobs and events only in a transaction, which keeps nothing when it fails", func(t *testing.T) { exportTransactions(t, open) })
}

// newExport is an export of holdID asked for at at, queued.
func newExport(holdID uuid.UUID, at time.Time) export.Export {
	return export.Export{ID: uuid.NewV7(), HoldID: holdID, State: export.StateQueued, RequestedBy: uuid.NewV7(), RequestedAt: at}
}

// finished is e as its job and its download leave it.
func finished(e export.Export, state export.State, parts int) export.Export {
	e.State, e.Failure, e.FinishedAt, e.Size, e.Parts, e.SHA256, e.KeyID = state, "", now, 10, parts, "ab", "key"
	e.Summary = export.Summary{Messages: 3, Files: 2, Conversations: 1}
	e.Steps, e.Failures, e.ProgressedAt = 4, 1, now
	return e
}

// insertExports stores es, each finished as saved, in one transaction.
func insertExports(t *testing.T, x export.Store, es ...export.Export) {
	t.Helper()
	err := x.InTx(t.Context(), func(ctx context.Context, tx export.Store) error {
		for _, e := range es {
			if err := tx.InsertExport(ctx, e); err != nil {
				return err
			}
			if err := tx.SaveExport(ctx, e); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func exportIDs(es []export.Export) []uuid.UUID {
	out := make([]uuid.UUID, len(es))
	for i, e := range es {
		out[i] = e.ID
	}
	return out
}

func exportKept(t *testing.T, open func(t *testing.T) (export.Store, holds.Store)) {
	x, s := open(t)
	ctx := t.Context()
	h := newHold(custodian("Ada"))
	insertHolds(t, s, h)
	if got, err := x.Hold(ctx, h.ID); err != nil || got.Matter != h.Matter || len(got.Custodians) != 1 {
		t.Errorf("the hold through the exports: %+v, %v", got, err)
	}
	if _, err := x.Hold(ctx, uuid.NewV7()); !errors.Is(err, holds.ErrNotFound) {
		t.Errorf("no hold: %v", err)
	}
	asked := newExport(h.ID, now)
	if err := x.InsertExport(ctx, finished(asked, export.StateQueued, 1)); err != nil {
		t.Fatal(err)
	}
	if got, err := x.Export(ctx, asked.ID); err != nil || !sameExport(got, asked) {
		t.Errorf("kept as asked, with no finish: %+v, %v", got, err)
	}
	if err := x.InsertExport(ctx, newExport(uuid.NewV7(), now)); err == nil {
		t.Error("an export of no hold was stored")
	}
	done := finished(asked, export.StateDownloaded, 2)
	done.DownloadedBy, done.DownloadedAt, done.Failure = uuid.NewV7(), now.Add(time.Hour), "none"
	change := done
	change.HoldID, change.RequestedBy, change.RequestedAt = uuid.NewV7(), uuid.NewV7(), now.Add(time.Hour)
	if err := x.SaveExport(ctx, change); err != nil {
		t.Fatal(err)
	}
	if got, err := x.Export(ctx, asked.ID); err != nil || !sameExport(got, done) {
		t.Errorf("the job's and download's fields changed, the request kept: %+v, %v", got, err)
	}
	ghost := newExport(h.ID, now)
	if err := x.SaveExport(ctx, ghost); err != nil {
		t.Errorf("a save of none: %v", err)
	}
	if _, err := x.Export(ctx, ghost.ID); !errors.Is(err, holds.ErrNotFound) {
		t.Errorf("a save of none stored it: %v", err)
	}
}

// sameExport compares two exports by their times' instants.
func sameExport(a, b export.Export) bool {
	times := func(e export.Export) [4]time.Time {
		return [4]time.Time{e.RequestedAt.UTC(), e.FinishedAt.UTC(), e.DownloadedAt.UTC(), e.ProgressedAt.UTC()}
	}
	if times(a) != times(b) {
		return false
	}
	a.RequestedAt, a.FinishedAt, a.DownloadedAt = time.Time{}, time.Time{}, time.Time{}
	b.RequestedAt, b.FinishedAt, b.DownloadedAt = time.Time{}, time.Time{}, time.Time{}
	a.ProgressedAt, b.ProgressedAt = time.Time{}, time.Time{}
	return a == b
}

func exportsListed(t *testing.T, open func(t *testing.T) (export.Store, holds.Store)) {
	x, s := open(t)
	ctx := t.Context()
	h, other := newHold(custodian("Ada")), newHold(custodian("Bob"))
	insertHolds(t, s, h, other)
	first, second, third := newExport(h.ID, now), newExport(h.ID, now), newExport(h.ID, now)
	insertExports(t, x, first, second, newExport(other.ID, now), third)
	if list, err := x.ExportsOf(ctx, h.ID, 2); err != nil || !slices.Equal(exportIDs(list), []uuid.UUID{third.ID, second.ID}) {
		t.Errorf("the hold's newest two: %+v, %v", list, err)
	}
	if list, err := x.ExportsOf(ctx, uuid.NewV7(), 10); err != nil || len(list) != 0 {
		t.Errorf("of no hold: %+v, %v", list, err)
	}
}

func stale(t *testing.T, open func(t *testing.T) (export.Store, holds.Store)) {
	x, s := open(t)
	h := newHold(custodian("Ada"))
	insertHolds(t, s, h)
	cut := now.Add(time.Minute)
	downloaded := func(parts int) export.Export {
		e := finished(newExport(h.ID, now), export.StateDownloaded, parts)
		e.DownloadedBy, e.DownloadedAt = uuid.NewV7(), now
		return e
	}
	readyLong, queuedLong, downloadedLeft, expiredLeft := finished(newExport(h.ID, now), export.StateReady, 1), newExport(h.ID, now), downloaded(1),
		finished(newExport(h.ID, now), export.StateExpired, 1)
	readyFresh := finished(newExport(h.ID, now), export.StateReady, 1)
	readyFresh.FinishedAt = cut.Add(time.Minute)
	running := newExport(h.ID, cut.Add(time.Minute))
	running.State = export.StateRunning
	progressing := newExport(h.ID, now)
	progressing.State, progressing.ProgressedAt = export.StateRunning, cut.Add(time.Minute)
	insertExports(t, x, readyLong, queuedLong, readyFresh, running, progressing,
		downloadedLeft, downloaded(0), expiredLeft, finished(newExport(h.ID, now), export.StateFailed, 0))
	got, err := x.Stale(t.Context(), cut)
	if want := []uuid.UUID{readyLong.ID, queuedLong.ID, downloadedLeft.ID, expiredLeft.ID}; err != nil || !slices.Equal(exportIDs(got), want) {
		t.Errorf("stale, by id: %v, %v; want %v", exportIDs(got), err, want)
	}
	if got, err := x.Stalled(t.Context(), cut); err != nil || !slices.Equal(got, []uuid.UUID{queuedLong.ID}) {
		t.Errorf("stalled: %v, %v; want the one queued long", got, err)
	}
	if got, err := x.Stalled(t.Context(), cut.Add(time.Hour)); err != nil || !slices.Equal(got, []uuid.UUID{queuedLong.ID, running.ID, progressing.ID}) {
		t.Errorf("stalled an hour later, by id: %v, %v", got, err)
	}
}

func exportForgotten(t *testing.T, open func(t *testing.T) (export.Store, holds.Store)) {
	x, s := open(t)
	ctx := t.Context()
	h := newHold(custodian("Ada"))
	insertHolds(t, s, h)
	ada := uuid.NewV7()
	asked, fetched, other := newExport(h.ID, now), finished(newExport(h.ID, now), export.StateDownloaded, 1), newExport(h.ID, now)
	asked.RequestedBy, fetched.DownloadedBy, fetched.DownloadedAt = ada, ada, now
	insertExports(t, x, asked, fetched, other)
	if err := x.ForgetActor(ctx, ada); err != nil {
		t.Fatal(err)
	}
	if got, _ := x.Export(ctx, asked.ID); got.RequestedBy != (uuid.UUID{}) {
		t.Errorf("asked for by the forgotten: %+v", got)
	}
	if got, _ := x.Export(ctx, fetched.ID); got.DownloadedBy != (uuid.UUID{}) || got.RequestedBy != fetched.RequestedBy || !got.DownloadedAt.Equal(now) {
		t.Errorf("downloaded by the forgotten: %+v", got)
	}
	if got, _ := x.Export(ctx, other.ID); got.RequestedBy != other.RequestedBy {
		t.Errorf("another's: %+v", got)
	}
}

func exportTransactions(t *testing.T, open func(t *testing.T) (export.Store, holds.Store)) {
	x, s := open(t)
	ctx := t.Context()
	h := newHold(custodian("Ada"))
	insertHolds(t, s, h)
	e := newExport(h.ID, now)
	insertExports(t, x, e)
	if _, err := x.ExportForUpdate(ctx, e.ID); err == nil {
		t.Error("a lock outside a transaction")
	}
	if err := x.Enqueue(ctx, e.ID); err == nil {
		t.Error("a job outside a transaction was queued; it would run with no change")
	}
	if err := x.Changed(ctx, h.ID, []uuid.UUID{h.CreatedBy}); err == nil {
		t.Error("an event outside a transaction was taken")
	}
	next := newExport(h.ID, now)
	boom := errors.New("boom")
	err := x.InTx(ctx, func(ctx context.Context, tx export.Store) error {
		if got, err := tx.ExportForUpdate(ctx, e.ID); err != nil || got.ID != e.ID {
			return errors.Join(err, errors.New("the locked export"))
		}
		if _, err := tx.ExportForUpdate(ctx, uuid.NewV7()); !errors.Is(err, holds.ErrNotFound) {
			return errors.Join(err, errors.New("a lock of none"))
		}
		if err := tx.InsertExport(ctx, next); err != nil {
			return err
		}
		if err := tx.Enqueue(ctx, next.ID); err != nil {
			return err
		}
		if err := tx.Changed(ctx, h.ID, []uuid.UUID{h.CreatedBy}); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("the transaction: %v", err)
	}
	if _, err := x.Export(ctx, next.ID); !errors.Is(err, holds.ErrNotFound) {
		t.Errorf("the failed transaction's export: %v", err)
	}
}
