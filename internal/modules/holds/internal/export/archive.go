// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package export

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"hash"
	"io"
	"math"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/module/blobparts"
)

// archive is an export's zip while a step writes on it. Go's zip.Writer
// keeps the directory, which ends the file, for as long as it writes, so
// each step has a zip.Writer of its own that begins where the step before
// ended (SetOffset); its directory is taken out of the file (endStep), and
// the last step writes all of them together (end).
type archive struct {
	*zip.Writer
	out  *blobparts.Writer
	sum  hash.Hash
	size int64
	// closing takes what the step's zip.Writer writes while it closes.
	closing *bytes.Buffer
}

// openArchive goes on with a file of size bytes in out, whose SHA-256 so
// far is sum.
func openArchive(out *blobparts.Writer, sum hash.Hash, size int64) *archive {
	a := &archive{out: out, sum: sum, size: size}
	a.Writer = zip.NewWriter(target{a})
	a.SetOffset(size)
	return a
}

// target is the archive as its zip.Writer writes to it.
type target struct{ a *archive }

func (t target) Write(p []byte) (int, error) {
	if t.a.closing != nil {
		return t.a.closing.Write(p)
	}
	return t.a.append(p)
}

// append writes p to the file.
func (a *archive) append(p []byte) (int, error) {
	n, err := a.out.Write(p)
	a.sum.Write(p[:n])
	a.size += int64(n)
	return n, err
}

// endStep ends the step's last entry in the file and returns the directory
// records of the step's entries.
func (a *archive) endStep() ([]byte, error) {
	if err := a.Flush(); err != nil {
		return nil, err
	}
	a.closing = &bytes.Buffer{}
	if err := a.Close(); err != nil {
		return nil, err
	}
	b := a.closing.Bytes()
	a.closing = nil
	at, size, err := directoryOf(b)
	if err != nil {
		return nil, err
	}
	at -= a.size
	if at < 0 || size < 0 || at+size > int64(len(b)) {
		return nil, errDirectory
	}
	_, err = a.append(b[:at])
	return b[at : at+size], err
}

// end writes the directory of all steps, which ends the file, and stores
// its last part.
func (a *archive) end(directory []byte, entries int) error {
	at := a.size
	if _, err := a.append(directory); err != nil {
		return err
	}
	if _, err := a.append(directoryEnd(entries, len(directory), int(at))); err != nil {
		return err
	}
	return a.out.Close()
}

var errDirectory = errors.New("holds/export: the zip's directory is not where it says")

// The records that end a zip (APPNOTE.TXT 4.3.14 to 4.3.16).
const (
	end64Signature     = 0x06064b50
	locator64Signature = 0x07064b50
	endSignature       = 0x06054b50
	end64Len           = 56
	locator64Len       = 20
	endLen             = 22
	zipVersion45       = 45
)

// directoryOf reads where the directory of a zip that ends with b begins
// and how long it is.
func directoryOf(b []byte) (at, size int64, err error) {
	if len(b) < endLen || binary.LittleEndian.Uint32(b[len(b)-endLen:]) != endSignature {
		return 0, 0, errDirectory
	}
	end := b[len(b)-endLen:]
	size32, at32 := binary.LittleEndian.Uint32(end[12:]), binary.LittleEndian.Uint32(end[16:])
	if size32 != math.MaxUint32 && at32 != math.MaxUint32 {
		return int64(at32), int64(size32), nil
	}
	const all = end64Len + locator64Len + endLen
	if len(b) < all || binary.LittleEndian.Uint32(b[len(b)-all:]) != end64Signature {
		return 0, 0, errDirectory
	}
	end = b[len(b)-all:]
	size64, at64 := binary.LittleEndian.Uint64(end[40:]), binary.LittleEndian.Uint64(end[48:])
	if size64 > math.MaxInt64 || at64 > math.MaxInt64 {
		return 0, 0, errDirectory
	}
	return int64(at64), int64(size64), nil
}

// directoryEnd is what follows a directory of entries records in size bytes
// at at, with the zip64 records where a number needs them.
func directoryEnd(entries, size, at int) []byte {
	le := binary.LittleEndian
	var b []byte
	if entries >= math.MaxUint16 || size >= math.MaxUint32 || at >= math.MaxUint32 {
		b = le.AppendUint32(b, end64Signature)
		b = le.AppendUint64(b, end64Len-12) // the record without its first two fields
		b = le.AppendUint16(b, zipVersion45)
		b = le.AppendUint16(b, zipVersion45)
		b = le.AppendUint64(b, 0) // both disk numbers
		b = le.AppendUint64(b, safecast.IntToUint64(entries))
		b = le.AppendUint64(b, safecast.IntToUint64(entries))
		b = le.AppendUint64(b, safecast.IntToUint64(size))
		b = le.AppendUint64(b, safecast.IntToUint64(at))
		b = le.AppendUint32(b, locator64Signature)
		b = le.AppendUint32(b, 0)
		b = le.AppendUint64(b, safecast.IntToUint64(at+size))
		b = le.AppendUint32(b, 1)
		entries, size, at = math.MaxUint16, math.MaxUint32, math.MaxUint32
	}
	b = le.AppendUint32(b, endSignature)
	b = le.AppendUint32(b, 0) // both disk numbers
	b = le.AppendUint16(b, uint16(entries))
	b = le.AppendUint16(b, uint16(entries))
	b = le.AppendUint32(b, uint32(size))
	b = le.AppendUint32(b, uint32(at))
	return le.AppendUint16(b, 0) // no comment
}

var _ io.Writer = target{}
