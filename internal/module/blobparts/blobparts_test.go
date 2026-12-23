// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package blobparts_test

import (
	"bytes"
	"fmt"
	"io"
	"testing"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/module/blobparts"
)

func key(i int) string { return fmt.Sprintf("t/%06d", i) }

// A file written as parts reads back whole and at any offset, and goes
// with its parts.
func TestAFileWrittenInPartsReadsBack(t *testing.T) {
	blobs := membackend.New()
	body := bytes.Repeat([]byte("0123456789"), blobparts.Size/10+7)
	first := blobparts.NewWriter(t.Context(), blobs, key)
	if _, err := first.Write(body[:100]); err != nil {
		t.Fatal(err)
	}
	// A later step goes on with what the first had not stored.
	w := blobparts.Resume(t.Context(), blobs, key, first.Parts(), first.Tail())
	if _, err := w.Write(body[100:]); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil || w.Parts() != 2 || w.Size() != int64(len(body)) {
		t.Fatalf("wrote %d parts of %d bytes, %v", w.Parts(), w.Size(), err)
	}
	got, err := io.ReadAll(blobparts.Reader(t.Context(), blobs, key, w.Size()))
	if err != nil || !bytes.Equal(got, body) {
		t.Fatalf("read back %d bytes, %v", len(got), err)
	}
	at := make([]byte, 20)
	_, err = blobparts.NewReaderAt(t.Context(), blobs, key, w.Size()).ReadAt(at, blobparts.Size-10)
	if err != nil || !bytes.Equal(at, body[blobparts.Size-10:blobparts.Size+10]) {
		t.Fatalf("across parts %q, %v", at, err)
	}
	if err := blobparts.Delete(t.Context(), blobs, key, w.Parts()+1); err != nil {
		t.Fatal(err)
	}
	if _, _, err := blobs.Get(t.Context(), key(0)); err == nil {
		t.Error("a part stayed")
	}
}
