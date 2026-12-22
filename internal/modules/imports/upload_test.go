// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package imports_test

import (
	"bytes"
	"errors"
	"io"
	"testing"
	"testing/synctest"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/imports"
)

// during is a body that runs do once, before its first byte.
type during struct {
	io.Reader
	do func()
}

func (d *during) Read(p []byte) (int, error) {
	if d.do != nil {
		do := d.do
		d.do = nil
		do()
	}
	return d.Reader.Read(p)
}

// An upload that takes longer than a quiet import may last is still
// uploading: it does not show as interrupted and nobody can delete it.
func TestALongUploadIsNotInterrupted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, imports.DefaultSettings)
		h.bubble = true
		archive := exportZip(t)
		body := &during{Reader: bytes.NewReader(archive), do: func() {
			time.Sleep(3 * imports.DefaultSettings.StalledAfter)
			runs, _, err := h.service.Runs(h.admin, uuid.UUID{}, 1)
			if err != nil || len(runs) != 1 || runs[0].State != imports.StateUploading {
				t.Errorf("while it uploads: %+v, %v", runs, err)
				return
			}
			if err := h.service.Delete(h.admin, runs[0].ID); !errors.Is(err, imports.ErrConflict) {
				t.Errorf("deleted while it uploads: %v", err)
			}
		}}
		r, err := h.service.Upload(h.admin, body, int64(len(archive)))
		if err != nil || r.State != imports.StateAnalyzing {
			t.Errorf("the upload: %+v, %v", r, err)
		}
	})
}

// An upload whose run is gone when it ends, or whose end cannot be saved,
// leaves no archive behind: nothing would ever name it again.
func TestAnUploadWithoutARunLeavesNoArchive(t *testing.T) {
	h := newHarness(t, imports.DefaultSettings)
	archive := exportZip(t)
	body := &during{Reader: bytes.NewReader(archive), do: func() {
		runs, _, err := h.service.Runs(h.admin, uuid.UUID{}, 1)
		if err != nil || len(runs) != 1 {
			t.Errorf("runs %v, %v", runs, err)
			return
		}
		h.now = h.now.Add(imports.DefaultSettings.StalledAfter + 1)
		if err := h.service.Delete(h.admin, runs[0].ID); err != nil {
			t.Error(err)
		}
	}}
	if _, err := h.service.Upload(h.admin, body, int64(len(archive))); err == nil {
		t.Error("an upload into a deleted import was taken")
	}
	if n := h.blobs.Len(); n != 0 {
		t.Errorf("%d objects stayed", n)
	}
}
