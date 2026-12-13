// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package steps

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/imports"

	"github.com/bds421/rho-kit/infra/v2/storage"

	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/mattermost"
)

// copyJSONL inflates the archive's JSONL file into parts of PartSize of
// its own, which the passes then read at a byte offset: inflating a
// deflated file can only start at its beginning, so a step that read the
// lines from the zip would inflate everything before them again. Each
// step skips what is copied, copies until its budget is spent (at least
// one part) and records each part after it is stored. The file is at most
// Settings.MaxJSONL, so the skip stays inside the budget; a step whose skip
// spent it would store nothing new, and every later one less, so the run
// fails as copyTooSlow instead.
func (w *worker) copyJSONL(ctx context.Context, started, deadline time.Time) error {
	if w.arc.JSONL.UncompressedSize64 > uint64(w.s.settings.MaxJSONL) { //nolint:gosec // a positive setting
		return archiveError{imports.FailureExpandsTooFar}
	}
	body, err := w.arc.JSONL.Open()
	if err != nil {
		return archiveError{imports.FailureNotZip}
	}
	defer func() { _ = body.Close() }()
	if _, err := io.CopyN(io.Discard, body, w.r.JSONLSize); err != nil {
		return readFailure(err)
	}
	if w.r.JSONLSize > 0 && !started.After(deadline) && w.s.p.Now().After(deadline) {
		return archiveError{imports.FailureCopyTooSlow}
	}
	buf := make([]byte, mattermost.PartSize)
	for {
		n, err := io.ReadFull(body, buf)
		end := errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
		if err != nil && !end {
			return readFailure(err)
		}
		if err := w.storePart(ctx, buf[:n]); err != nil {
			return err
		}
		if end {
			w.r.JSONLCopied = true
			return w.save(ctx, true)
		}
		if past := w.s.p.Now().After(deadline); past {
			return w.save(ctx, true)
		}
		if err := w.checkpoint(ctx); err != nil {
			return err
		}
	}
}

// storePart stores the next part of the JSONL file, if there is one.
func (w *worker) storePart(ctx context.Context, part []byte) error {
	if len(part) == 0 {
		return nil
	}
	key := mattermost.JSONLKey(w.r.ID, int(w.r.JSONLSize/mattermost.PartSize))
	if err := w.s.p.Blobs.Put(ctx, key, bytes.NewReader(part), storage.ObjectMeta{ContentType: "application/octet-stream"}); err != nil {
		return fmt.Errorf("store the JSONL file: %w", err)
	}
	w.r.JSONLSize += int64(len(part))
	return nil
}

// readFailure is a damaged archive as notZip, any other error as it is.
func readFailure(err error) error {
	if mattermost.Corrupt(err) {
		return archiveError{imports.FailureNotZip}
	}
	return fmt.Errorf("inflate the JSONL file: %w", err)
}

// checkpoint records how far the run came without telling the admins: a
// copy saves after every part.
func (w *worker) checkpoint(ctx context.Context) error {
	return w.s.p.Store.InTx(ctx, func(ctx context.Context, tx imports.Store) error {
		current, err := tx.RunForUpdate(ctx, w.r.ID)
		if err != nil {
			return err
		}
		if current.State != w.r.State {
			return fmt.Errorf("%w: the run is %s", imports.ErrConflict, current.State)
		}
		w.r.UpdatedAt = w.s.p.Now()
		return tx.SaveRun(ctx, w.r)
	})
}
