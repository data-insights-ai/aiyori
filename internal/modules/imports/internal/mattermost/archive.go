// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mattermost

import (
	"archive/zip"
	"compress/flate"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage"
	"github.com/bds421/rho-kit/infra/v2/storage/encryption"

	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/module/blobparts"
)

// Blobs is the blob store that holds a run's archive, one object read at
// any offset (storage.OpenReaderAt), and its inflated JSONL file in parts.
type Blobs = storage.Storage

// PartSize is the size of one part of the inflated JSONL file
// (blobparts).
const PartSize = blobparts.Size

// The failures of an archive, which end its import.
const (
	FailureNotZip         = "notZip"
	FailureTooManyEntries = "tooManyEntries"
	FailureUnsafePath     = "unsafePath"
	FailureExpandsTooFar  = "expandsTooFar"
	FailureNoJSONL        = "noJsonl"
	FailureChanged        = "archiveChanged"
)

// ArchiveError is a failure of the archive, which ends the import.
type ArchiveError struct{ Failure string }

func (e ArchiveError) Error() string { return "imports: archive: " + e.Failure }

// ArchiveKey is where a run's archive lives in the blob store.
func ArchiveKey(runID uuid.UUID) string { return fmt.Sprintf("imports/%s/archive", runID) }

// JSONLKey is where part i of a run's inflated JSONL file lives in the blob
// store; the parts are numbered so they list in order.
func JSONLKey(runID uuid.UUID, i int) string { return fmt.Sprintf("imports/%s/jsonl/%06d", runID, i) }

// StoreArchive writes body to the blob store as the run's archive, at
// most limit bytes, and returns its size. size is the body's length when
// the client said it (Content-Length), 0 when not: with it the encrypted
// store streams the archive to S3, without it S3's backend spools it to
// disk first. A body over the limit, or a size over it, is ErrTooLarge;
// on any failure the caller deletes what may be stored.
func StoreArchive(ctx context.Context, blobs Blobs, runID uuid.UUID, body io.Reader, size, limit int64) (int64, error) {
	if size > limit {
		return 0, ErrTooLarge
	}
	limited := files.LimitSize(body, limit)
	err := blobs.Put(ctx, ArchiveKey(runID), limited, storage.ObjectMeta{ContentType: "application/zip", Size: max(size, 0)})
	if limited.Count() > limit {
		err = ErrTooLarge // the store may wrap or redact the reader's error
	}
	if err != nil {
		return 0, err
	}
	return limited.Count(), nil
}

// DeleteArchive removes a run's archive and its inflated JSONL file of
// jsonlSize bytes: one part more than that names, which a crash may have
// stored before the run recorded it. An object already gone is no error.
func DeleteArchive(ctx context.Context, blobs Blobs, runID uuid.UUID, jsonlSize int64) error {
	jsonl := func(i int) string { return JSONLKey(runID, i) }
	return errors.Join(blobs.Delete(ctx, ArchiveKey(runID)), blobparts.Delete(ctx, blobs, jsonl, int(jsonlSize/PartSize)+1))
}

// ErrTooLarge is an archive over its limit.
var ErrTooLarge = errors.New("imports: archive too large")

// Changed reports an error of an archive, or its JSONL file, that no
// retry mends: it changed, was cut short or is gone since its step opened
// it, or no longer authenticates as what the store sealed. A store without
// ranged reads (no deployment has one) fails the same way rather than on
// every retry.
func Changed(err error) bool {
	return errors.Is(err, storage.ErrObjectChanged) || errors.Is(err, storage.ErrInvalidRange) || errors.Is(err, storage.ErrObjectNotFound) ||
		errors.Is(err, encryption.ErrInvalidCiphertext) || errors.Is(err, storage.ErrRangeUnavailable)
}

// Archive is a checked zip of a bulk export: its JSONL file and every
// file by its name.
type Archive struct {
	JSONL *zip.File
	files map[string]*zip.File
}

// OpenArchive opens a run's archive and checks it as untrusted input: a
// zip, within the bounds of entries and expanded size, without a name
// that leaves it or appears twice, without an entry that expands
// suspiciously far, and with exactly one JSONL file.
func OpenArchive(ctx context.Context, blobs Blobs, runID uuid.UUID, maxEntries int, maxExpanded int64) (*Archive, error) {
	zr, err := openZip(ctx, blobs, runID)
	if err != nil {
		return nil, err
	}
	if len(zr.File) > maxEntries {
		return nil, ArchiveError{FailureTooManyEntries}
	}
	a := &Archive{files: make(map[string]*zip.File, len(zr.File))}
	var expanded uint64
	limit := uint64(maxExpanded) //nolint:gosec // a positive setting
	for _, f := range zr.File {
		if err := a.add(f); err != nil {
			return nil, err
		}
		expanded += f.UncompressedSize64
		if expanded > limit || bomb(f) {
			return nil, ArchiveError{FailureExpandsTooFar}
		}
	}
	if a.JSONL == nil {
		return nil, ArchiveError{FailureNoJSONL}
	}
	return a, nil
}

func (a *Archive) add(f *zip.File) error {
	if strings.HasSuffix(f.Name, "/") {
		return nil // a directory holds nothing to read
	}
	name, ok := CleanPath(f.Name)
	if !ok || name != f.Name {
		return ArchiveError{FailureUnsafePath}
	}
	if _, twice := a.files[name]; twice {
		return ArchiveError{FailureUnsafePath}
	}
	a.files[name] = f
	// Mattermost writes its JSONL at the archive's root; a .jsonl under
	// data/ is an attachment someone posted.
	if strings.HasSuffix(name, ".jsonl") && !strings.Contains(name, "/") {
		if a.JSONL != nil {
			return ArchiveError{FailureNoJSONL}
		}
		a.JSONL = f
	}
	return nil
}

// bomb reports an entry that expands more than a thousandfold beyond a
// mebibyte: text and images compress far less.
func bomb(f *zip.File) bool {
	return f.UncompressedSize64 > 1<<20 && f.UncompressedSize64/max(f.CompressedSize64, 1) > 1000
}

// File opens a file of the archive, read at most to its declared size
// (archive/zip refuses more and checks its checksum).
func (a *Archive) File(name string) (*zip.File, bool) {
	f, ok := a.files[name]
	return f, ok
}

// Corrupt reports an error of a damaged entry of the archive, which no
// retry mends.
func Corrupt(err error) bool {
	_, flateErr := errors.AsType[flate.CorruptInputError](err)
	return flateErr || errors.Is(err, zip.ErrFormat) || errors.Is(err, zip.ErrChecksum) || errors.Is(err, zip.ErrAlgorithm)
}

// openZip opens the run's archive as a zip: an archive that is no zip, or
// changed since it was stored, is its ArchiveError.
func openZip(ctx context.Context, blobs Blobs, runID uuid.UUID) (*zip.Reader, error) {
	ra, err := storage.OpenReaderAt(ctx, blobs, ArchiveKey(runID))
	if err == nil {
		var zr *zip.Reader
		if zr, err = zip.NewReader(ra, ra.Size()); err == nil {
			return zr, nil
		}
	}
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case Changed(err):
		return nil, ArchiveError{FailureChanged}
	case errors.Is(err, zip.ErrFormat) || errors.Is(err, zip.ErrAlgorithm) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF):
		return nil, ArchiveError{FailureNotZip}
	}
	return nil, err // the blob store
}
