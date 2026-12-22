// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package blobparts keeps a file in the blob store as parts of Size, for
// a file that grows over several steps, each storing the parts it
// finished (an import's inflated JSONL file), or that is streamed into
// the store as it is made (a legal hold's export). A part's key comes
// from the caller.
package blobparts

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/bds421/rho-kit/infra/v2/storage"
)

// Size is the size of one part.
const Size = 4 << 20

// Blobs is the blob store the parts live in.
type Blobs interface {
	Put(ctx context.Context, key string, r io.Reader, meta storage.ObjectMeta) error
	Get(ctx context.Context, key string) (io.ReadCloser, storage.ObjectMeta, error)
	Delete(ctx context.Context, key string) error
}

// Key names part i of a file.
type Key func(i int) string

var octets = storage.ObjectMeta{ContentType: "application/octet-stream"}

// Delete removes the first n parts; a part already gone is no error.
func Delete(ctx context.Context, blobs Blobs, key Key, n int) error {
	var errs []error
	for i := range n {
		if err := blobs.Delete(ctx, key(i)); err != nil && !errors.Is(err, storage.ErrObjectNotFound) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Writer writes a file as parts while it is written: a zip streamed into
// the store. Close stores the last part; Size and Parts say what it
// wrote.
type Writer struct {
	ctx   context.Context
	blobs Blobs
	key   Key
	buf   []byte
	size  int64
	parts int
}

// NewWriter is a Writer of parts named by key.
func NewWriter(ctx context.Context, blobs Blobs, key Key) *Writer {
	return &Writer{ctx: ctx, blobs: blobs, key: key, buf: make([]byte, 0, Size)}
}

// Resume is a Writer that goes on after the first parts parts, all full,
// with tail as the beginning of the next: what Parts and Tail said of the
// Writer before.
func Resume(ctx context.Context, blobs Blobs, key Key, parts int, tail []byte) *Writer {
	w := NewWriter(ctx, blobs, key)
	w.parts, w.size, w.buf = parts, int64(parts)*Size, append(w.buf, tail...)
	return w
}

// Tail is what it wrote but has not stored yet.
func (w *Writer) Tail() []byte { return w.buf }

// Write implements io.Writer.
func (w *Writer) Write(p []byte) (int, error) {
	n := 0
	for len(p) > 0 {
		k := copy(w.buf[len(w.buf):cap(w.buf)], p)
		w.buf, p, n = w.buf[:len(w.buf)+k], p[k:], n+k
		if len(w.buf) == cap(w.buf) {
			if err := w.flush(); err != nil {
				return n, err
			}
		}
	}
	return n, nil
}

// Close implements io.Closer: it stores what is left.
func (w *Writer) Close() error {
	if len(w.buf) == 0 {
		return nil
	}
	return w.flush()
}

// Size is how many bytes it stored; Parts in how many parts.
func (w *Writer) Size() int64 { return w.size }

// Parts is how many parts it stored.
func (w *Writer) Parts() int { return w.parts }

func (w *Writer) flush() error {
	if err := w.blobs.Put(w.ctx, w.key(w.parts), bytes.NewReader(w.buf), octets); err != nil {
		return fmt.Errorf("store part %d: %w", w.parts, err)
	}
	w.size += int64(len(w.buf))
	w.parts++
	w.buf = w.buf[:0]
	return nil
}

// ReaderAt reads a file of size bytes stored in parts at any offset, one
// part at a time, keeping the last few parts it read.
type ReaderAt struct {
	ctx   context.Context
	blobs Blobs
	key   Key
	size  int64
	cache map[int][]byte
	order []int
}

// cached is how many parts a ReaderAt keeps.
const cached = 4

// NewReaderAt is a ReaderAt of the file of size bytes in parts named by
// key.
func NewReaderAt(ctx context.Context, blobs Blobs, key Key, size int64) *ReaderAt {
	return &ReaderAt{ctx: ctx, blobs: blobs, key: key, size: size, cache: map[int][]byte{}}
}

// ReadAt implements io.ReaderAt.
func (c *ReaderAt) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, errors.New("blobparts: negative offset")
	}
	n := 0
	for n < len(p) {
		at := off + int64(n)
		if at >= c.size {
			return n, io.EOF
		}
		part, err := c.part(int(at / Size))
		if err != nil {
			return n, err
		}
		inPart := int(at % Size)
		if inPart >= len(part) {
			return n, io.ErrUnexpectedEOF
		}
		n += copy(p[n:], part[inPart:])
	}
	return n, nil
}

func (c *ReaderAt) part(i int) ([]byte, error) {
	if b, ok := c.cache[i]; ok {
		return b, nil
	}
	r, _, err := c.blobs.Get(c.ctx, c.key(i))
	if err != nil {
		return nil, fmt.Errorf("read part %d: %w", i, err)
	}
	defer func() { _ = r.Close() }()
	b, err := io.ReadAll(io.LimitReader(r, Size+1))
	if err != nil {
		return nil, fmt.Errorf("read part %d: %w", i, err)
	}
	if len(c.order) >= cached {
		delete(c.cache, c.order[0])
		c.order = c.order[1:]
	}
	c.cache[i], c.order = b, append(c.order, i)
	return b, nil
}

// Reader reads the whole file from the start, for a download.
func Reader(ctx context.Context, blobs Blobs, key Key, size int64) io.Reader {
	return io.NewSectionReader(NewReaderAt(ctx, blobs, key, size), 0, size)
}
