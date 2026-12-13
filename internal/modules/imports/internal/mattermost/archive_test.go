// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mattermost

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"testing"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage"
	"github.com/bds421/rho-kit/infra/v2/storage/encryption"
	"github.com/bds421/rho-kit/infra/v2/storage/membackend"
)

// storedZip is a zip whose JSONL file is stored, not deflated, and spans
// more than the blocks OpenReaderAt reads at its open.
func storedZip(t *testing.T, fill byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.CreateHeader(&zip.FileHeader{Name: "export.jsonl", Method: zip.Store})
	if err == nil {
		_, err = w.Write(bytes.Repeat([]byte{fill}, 3<<20))
	}
	if err = errors.Join(err, zw.Close()); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// blobStore is the api's chain: the encrypted store over a backend with
// ranged reads, which the test also reaches beneath the encryption.
func blobStore() (Blobs, *membackend.Backend) {
	raw := membackend.New()
	return encryption.New(raw, encryption.StaticKey(bytes.Repeat([]byte{7}, 32))), raw
}

// An archive is one encrypted object of at most its limit, whether the
// client said its size or not.
func TestAnArchiveIsOneObjectWithinItsLimit(t *testing.T) {
	blobs, raw := blobStore()
	id := uuid.NewV7()
	body := storedZip(t, 'a')
	n := int64(len(body))
	for _, size := range []int64{0, n} {
		if _, err := StoreArchive(t.Context(), blobs, id, bytes.NewReader(body), size, n-1); !errors.Is(err, ErrTooLarge) {
			t.Errorf("size %d over the limit: %v", size, err)
		}
		if got, err := StoreArchive(t.Context(), blobs, id, bytes.NewReader(body), size, n); err != nil || got != n || raw.Len() != 1 {
			t.Fatalf("size %d at the limit: %d, %v, %d objects", size, got, err, raw.Len())
		}
		if _, err := OpenArchive(t.Context(), blobs, id, 10, 1<<30); err != nil {
			t.Errorf("size %d: open %v", size, err)
		}
	}
	if _, err := StoreArchive(t.Context(), blobs, id, bytes.NewReader(body[:n-1]), n, n); err == nil {
		t.Error("a body shorter than its size was stored")
	}
}

// An archive replaced after its step opened it, gone, or no longer what
// the store sealed fails as changed, which no retry mends.
func TestAnArchiveIsReadAsItWasOpened(t *testing.T) {
	blobs, raw := blobStore()
	id := uuid.NewV7()
	if _, err := StoreArchive(t.Context(), blobs, id, bytes.NewReader(storedZip(t, 'a')), 0, 1<<30); err != nil {
		t.Fatal(err)
	}
	arc, err := OpenArchive(t.Context(), blobs, id, 10, 1<<30)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := StoreArchive(t.Context(), blobs, id, bytes.NewReader(storedZip(t, 'b')), 0, 1<<30); err != nil {
		t.Fatal(err)
	}
	r, err := arc.JSONL.Open()
	if err == nil {
		_, err = io.Copy(io.Discard, r)
	}
	if !Changed(err) {
		t.Errorf("a replaced archive: %v", err)
	}
	if err := raw.Put(t.Context(), ArchiveKey(id), bytes.NewReader(storedZip(t, 'c')), storage.ObjectMeta{}); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenArchive(t.Context(), blobs, id, 10, 1<<30); !errors.Is(err, ArchiveError{FailureChanged}) {
		t.Errorf("an archive the store did not seal: %v", err)
	}
	if err := DeleteArchive(t.Context(), blobs, id, 0); err != nil || raw.Len() != 0 {
		t.Errorf("delete: %v, %d objects", err, raw.Len())
	}
	if _, err := OpenArchive(t.Context(), blobs, id, 10, 1<<30); !errors.Is(err, ArchiveError{FailureChanged}) {
		t.Errorf("a deleted archive: %v", err)
	}
}

// The export's JSONL is the one at the archive's root: a .jsonl file
// someone posted is an attachment under data/, and a second one at the
// root leaves no single JSONL.
func TestTheJSONLIsTheOneAtTheRoot(t *testing.T) {
	zipOf := func(names ...string) []byte {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for _, n := range names {
			if _, err := zw.Create(n); err != nil {
				t.Fatal(err)
			}
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	blobs, _ := blobStore()
	open := func(body []byte) (*Archive, error) {
		id := uuid.NewV7()
		if _, err := StoreArchive(t.Context(), blobs, id, bytes.NewReader(body), 0, 1<<20); err != nil {
			t.Fatal(err)
		}
		return OpenArchive(t.Context(), blobs, id, 10, 1<<20)
	}
	arc, err := open(zipOf("data/2026/teams/a/log.jsonl", "import.jsonl", "data/2026/teams/b/x.jsonl"))
	if err != nil || arc.JSONL.Name != "import.jsonl" {
		t.Errorf("attachments ending in .jsonl: %v", err)
	}
	if _, err := open(zipOf("import.jsonl", "other.jsonl")); !errors.Is(err, ArchiveError{FailureNoJSONL}) {
		t.Errorf("two at the root: %v", err)
	}
}
