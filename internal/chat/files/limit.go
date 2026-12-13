// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package files

import (
	"errors"
	"io"
	"sync/atomic"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// SizeLimit counts what it reads and fails with ErrTooLarge once more
// than max bytes came, so the blob store stops writing. It keeps the first
// error of the body's reader, the client's, whatever the blob store makes
// of it. At the end of the body it sets done and calls onDone, once.
type SizeLimit struct {
	r      io.Reader
	n      int64
	max    int64
	err    error
	done   atomic.Bool
	onDone func()
}

// LimitSize is a SizeLimit of max bytes on r.
func LimitSize(r io.Reader, max int64) *SizeLimit { return &SizeLimit{r: r, max: max} }

// Count is how many bytes were read.
func (c *SizeLimit) Count() int64 { return c.n }

// Read implements io.Reader.
func (c *SizeLimit) Read(p []byte) (int, error) {
	if room := c.max + 1 - c.n; int64(len(p)) > room {
		p = p[:room]
	}
	n, err := c.r.Read(p)
	c.n += int64(n)
	if err != nil && !errors.Is(err, io.EOF) && c.err == nil {
		c.err = err
	}
	if c.n > c.max {
		return n, chat.ErrTooLarge
	}
	if errors.Is(err, io.EOF) && !c.done.Swap(true) && c.onDone != nil {
		c.onDone()
	}
	return n, err
}
