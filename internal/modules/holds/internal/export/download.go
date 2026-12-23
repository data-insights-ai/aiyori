// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package export

import (
	"context"
	"errors"
	"io"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/module/blobparts"
	"github.com/data-insights-ai/aiyori/internal/modules/holds"
)

// ErrGone is an export downloaded, expired or failed: it has no file.
var ErrGone = errors.New("holds/export: the export was downloaded, expired or failed")

// ErrNotReady is an export still being written.
var ErrNotReady = errors.New("holds/export: the export is not ready yet")

// Download hands out a ready export once: it is marked downloaded before
// its first byte, and its parts go once the body is read or closed.
func (s *Service) Download(ctx context.Context, holdID, id uuid.UUID, reason string) (Export, io.ReadCloser, error) {
	p, err := holds.Caller(ctx)
	if err != nil {
		return Export{}, nil, err
	}
	if err := holds.CheckReason(reason); err != nil {
		return Export{}, nil, err
	}
	st := holds.Step{ID: uuid.NewV7(), HoldID: holdID, Action: holds.StepExportDownloaded, ActorID: p.UserID, Reason: reason, ExportID: id, At: s.p.Now()}
	var e Export
	err = s.changed(ctx, holdID, func(ctx context.Context, tx Store) error {
		if e, err = tx.ExportForUpdate(ctx, id); err != nil {
			return err
		}
		switch {
		case e.HoldID != holdID:
			return holds.ErrNotFound
		case e.State == StateQueued || e.State == StateRunning:
			return ErrNotReady
		case e.State != StateReady:
			return ErrGone
		}
		e.State, e.DownloadedBy, e.DownloadedAt = StateDownloaded, p.UserID, st.At
		if err := tx.SaveExport(ctx, e); err != nil {
			return err
		}
		return tx.InsertStep(ctx, st)
	})
	if err != nil {
		return Export{}, nil, err
	}
	s.p.Audit.Record(ctx, audit.Entry{Action: audit.HoldExportDownloaded, Target: holds.Target(holdID), Actor: p.UserID, KeyID: p.KeyID,
		Details: map[string]string{"step": st.ID.String(), "export": id.String(), "sha256": e.SHA256}})
	body := blobparts.Reader(context.WithoutCancel(ctx), s.p.Blobs, partKey(id), e.Size)
	return e, &onClose{Reader: body, close: func() error { return s.dropParts(context.WithoutCancel(ctx), e.ID) }}, nil
}

// onClose runs close once, when the body is closed.
type onClose struct {
	io.Reader
	close func() error
	done  bool
}

func (o *onClose) Close() error {
	if o.done {
		return nil
	}
	o.done = true
	return o.close()
}
