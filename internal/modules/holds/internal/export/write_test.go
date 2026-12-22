// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package export

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"math"
	"testing"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/module/blobparts"
)

// Write writes the whole export of req to w in one step, for the tests of
// what an export holds.
func Write(ctx context.Context, w io.Writer, src Source, req Request, signer Signer) (Summary, error) {
	s := NewService(Ports{Source: src, Blobs: membackend.New()})
	x := s.begin(ctx, req)
	for done := false; !done; {
		var err error
		if done, err = x.next(); err != nil {
			return x.head.Summary, err
		}
	}
	if err := x.sign(signer); err != nil {
		return x.head.Summary, err
	}
	directory, err := x.zip.endStep()
	if err != nil {
		return x.head.Summary, err
	}
	if err := x.zip.end(directory, len(x.files)+2); err != nil {
		return x.head.Summary, err
	}
	_, err = io.Copy(w, blobparts.Reader(ctx, s.p.Blobs, partKey(req.ExportID), x.zip.size))
	return x.head.Summary, err
}

// A zip of more entries than its plain directory counts, written in two
// steps, is one zip that Go's reader reads in full.
func TestAnArchiveOfTwoStepsIsOneZip(t *testing.T) {
	blobs := membackend.New()
	key := func(i int) string { return fmt.Sprintf("a/%06d", i) }
	const each = 33000
	fill := func(a *archive, step int) []byte {
		t.Helper()
		for i := range each {
			w, err := a.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("%d/%d", step, i), Method: zip.Deflate})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(w, "x"); err != nil {
				t.Fatal(err)
			}
		}
		directory, err := a.endStep()
		if err != nil {
			t.Fatal(err)
		}
		return directory
	}
	first := openArchive(blobparts.NewWriter(t.Context(), blobs, key), sha256.New(), 0)
	directory := fill(first, 0)
	tail := bytes.Clone(first.out.Tail())
	second := openArchive(blobparts.Resume(t.Context(), blobs, key, first.out.Parts(), tail), first.sum, first.size)
	directory = append(directory, fill(second, 1)...)
	if err := second.end(directory, 2*each); err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(blobparts.Reader(t.Context(), blobs, key, second.size))
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil || len(zr.File) != 2*each || zr.File[each].Name != "1/0" {
		t.Fatalf("%d entries, %v", len(zr.File), err)
	}
	r, err := zr.File[2*each-1].Open()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(r); err != nil || string(got) != "x" {
		t.Errorf("the last entry reads %q, %v", got, err)
	}
	if sum := sha256.Sum256(body); !bytes.Equal(sum[:], second.sum.Sum(nil)) {
		t.Error("the hash is not the file's")
	}
}

// A step that begins beyond what a plain zip addresses finds its directory
// too, and so does a reader of the end it writes.
func TestAnArchiveGoesOnBeyondFourGigabytes(t *testing.T) {
	at := int64(math.MaxUint32) + 10
	a := openArchive(blobparts.NewWriter(t.Context(), membackend.New(), func(i int) string { return fmt.Sprint(i) }), sha256.New(), at)
	w, err := a.CreateHeader(&zip.FileHeader{Name: "late", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(w, "x"); err != nil {
		t.Fatal(err)
	}
	directory, err := a.endStep()
	if err != nil || !bytes.Contains(directory, []byte("late")) || a.size <= at {
		t.Fatalf("directory %q, size %d, %v", directory, a.size, err)
	}
	gotAt, gotSize, err := directoryOf(directoryEnd(1, len(directory), int(a.size)))
	if err != nil || gotAt != a.size || gotSize != int64(len(directory)) {
		t.Errorf("the directory at %d of %d bytes, %v; want %d of %d", gotAt, gotSize, err, a.size, len(directory))
	}
	if _, _, err := directoryOf([]byte("no zip")); err == nil {
		t.Error("found a directory in no zip")
	}
}
