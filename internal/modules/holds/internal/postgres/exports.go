// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/holds"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/export"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// Exports implements export.Store.
type Exports struct{ base }

var _ export.Store = (*Exports)(nil)

// NewExports returns the exports on pool, whose jobs go on queue.
func NewExports(pool *pgxbackend.Pool, events *outbox.Writer, queue Queue) *Exports {
	return &Exports{newBase(pool, events, queue)}
}

// InTx implements export.Store.
func (s *Exports) InTx(ctx context.Context, fn func(context.Context, export.Store) error) error {
	return s.inTx(ctx, func(ctx context.Context) error { return fn(ctx, s) })
}

// Hold implements export.Store.
func (s *Exports) Hold(ctx context.Context, id uuid.UUID) (holds.Hold, error) {
	return s.hold(ctx, id, false)
}

// InsertExport implements export.Store.
func (s *Exports) InsertExport(ctx context.Context, e export.Export) error {
	return s.q(ctx).InsertExport(ctx, gen.InsertExportParams{
		ID: e.ID, HoldID: e.HoldID, State: string(e.State), RequestedBy: idPtr(e.RequestedBy), RequestedAt: e.RequestedAt,
	})
}

// Export implements export.Store.
func (s *Exports) Export(ctx context.Context, id uuid.UUID) (export.Export, error) {
	row, err := s.q(ctx).Export(ctx, id)
	return toExport(row), mapErr(err)
}

// ExportForUpdate implements export.Store; in InTx.
func (s *Exports) ExportForUpdate(ctx context.Context, id uuid.UUID) (export.Export, error) {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return export.Export{}, errors.New("holds/postgres: ExportForUpdate outside InTx")
	}
	row, err := s.q(ctx).ExportForUpdate(ctx, id)
	return toExport(row), mapErr(err)
}

// ExportsOf implements export.Store.
func (s *Exports) ExportsOf(ctx context.Context, holdID uuid.UUID, limit int) ([]export.Export, error) {
	rows, err := s.q(ctx).ExportsOf(ctx, gen.ExportsOfParams{HoldID: holdID, RowLimit: safecast.IntToInt32(min(limit, 200))})
	return toExports(rows), err
}

// SaveExport implements export.Store.
func (s *Exports) SaveExport(ctx context.Context, e export.Export) error {
	return s.q(ctx).SaveExport(ctx, gen.SaveExportParams{
		ID: e.ID, State: string(e.State), Failure: e.Failure, FinishedAt: timePtr(e.FinishedAt), Size: e.Size, Parts: safecast.IntToInt32(e.Parts),
		Sha256: e.SHA256, KeyID: e.KeyID, Messages: safecast.IntToInt32(e.Summary.Messages), Files: safecast.IntToInt32(e.Summary.Files),
		Conversations: safecast.IntToInt32(e.Summary.Conversations),
		DownloadedBy:  idPtr(e.DownloadedBy), DownloadedAt: timePtr(e.DownloadedAt),
		Steps: safecast.IntToInt32(e.Steps), Failures: safecast.IntToInt32(e.Failures), ProgressedAt: timePtr(e.ProgressedAt),
	})
}

// Stale implements export.Store.
func (s *Exports) Stale(ctx context.Context, before time.Time) ([]export.Export, error) {
	rows, err := s.q(ctx).StaleExports(ctx, &before)
	return toExports(rows), err
}

// Stalled implements export.Store.
func (s *Exports) Stalled(ctx context.Context, before time.Time) ([]uuid.UUID, error) {
	return s.q(ctx).StalledExports(ctx, before)
}

// Enqueue implements export.Store; in InTx.
func (s *Exports) Enqueue(ctx context.Context, id uuid.UUID) error {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return errors.New("holds/postgres: Enqueue outside InTx")
	}
	return s.queue.EnqueueTx(ctx, txOf(ctx), id)
}

// Changed implements export.Store.
func (s *Exports) Changed(ctx context.Context, holdID uuid.UUID, to []uuid.UUID) error {
	return s.changed(ctx, holdID, to)
}

// ForgetActor implements export.Store.
func (s *Exports) ForgetActor(ctx context.Context, person uuid.UUID) error {
	return s.q(ctx).ForgetExportActor(ctx, &person)
}

func toExports(rows []gen.HoldsExport) []export.Export {
	out := make([]export.Export, len(rows))
	for i, r := range rows {
		out[i] = toExport(r)
	}
	return out
}

func toExport(r gen.HoldsExport) export.Export {
	return export.Export{
		ID: r.ID, HoldID: r.HoldID, State: export.State(r.State), Failure: r.Failure, RequestedBy: maybe.Value(r.RequestedBy), RequestedAt: r.RequestedAt,
		FinishedAt: maybe.Value(r.FinishedAt), Size: r.Size, Parts: int(r.Parts), SHA256: r.Sha256, KeyID: r.KeyID,
		Summary:      export.Summary{Messages: int(r.Messages), Files: int(r.Files), Conversations: int(r.Conversations)},
		DownloadedBy: maybe.Value(r.DownloadedBy), DownloadedAt: maybe.Value(r.DownloadedAt),
		Steps: int(r.Steps), Failures: int(r.Failures), ProgressedAt: maybe.Value(r.ProgressedAt),
	}
}
