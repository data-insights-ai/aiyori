// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mattermost

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module/blobparts"
)

// Lines reads the inflated JSONL file a line at a time, from a byte
// offset: n counts the lines read, pos the bytes.
type Lines struct {
	r   *bufio.Reader
	n   int
	pos int64
}

// LinesOf reads a run's JSONL parts of size bytes from where the run
// stopped: done lines, at byte offset.
func LinesOf(ctx context.Context, blobs Blobs, runID uuid.UUID, size, offset int64, done int) *Lines {
	c := blobparts.NewReaderAt(ctx, blobs, func(i int) string { return JSONLKey(runID, i) }, size)
	return &Lines{r: bufio.NewReaderSize(io.NewSectionReader(c, offset, size-offset), 64<<10), n: done, pos: offset}
}

// MaxLineSize is the longest line read.
const MaxLineSize = 16 << 20

// ErrLineTooLong is a line over MaxLineSize; the reader skips past it.
var ErrLineTooLong = errors.New("imports: line too long")

// Next returns the next line without its end, ErrLineTooLong for one
// over MaxLineSize, or io.EOF after the last.
func (l *Lines) Next() ([]byte, error) {
	var line []byte
	for {
		part, err := l.r.ReadSlice('\n')
		l.pos += int64(len(part))
		if len(line)+len(part) <= MaxLineSize {
			line = append(line, part...)
		} else {
			if err := l.skip(err); err != nil {
				return nil, err
			}
			l.n++
			return nil, ErrLineTooLong
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if err != nil && (!errors.Is(err, io.EOF) || len(line) == 0) {
			return nil, err
		}
		l.n++
		return bytes.TrimRight(line, "\r\n"), nil
	}
}

// skip reads past the end of a line that is too long.
func (l *Lines) skip(err error) error {
	for errors.Is(err, bufio.ErrBufferFull) {
		var part []byte
		part, err = l.r.ReadSlice('\n')
		l.pos += int64(len(part))
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

// N is the number of lines read, Pos the bytes.
func (l *Lines) N() int { return l.n }

// Pos is the byte offset after the last line read.
func (l *Lines) Pos() int64 { return l.pos }
