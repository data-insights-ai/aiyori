// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mattermost

import (
	"bufio"
	"errors"
	"io"
	"strings"
	"testing"
)

// A line over MaxLineSize is skipped without holding it, and the lines
// after it are read as they are.
func TestALineTooLongIsSkippedAndCounted(t *testing.T) {
	text := "first\r\n" + strings.Repeat("x", MaxLineSize+10) + "\nlast"
	l := &Lines{r: bufio.NewReaderSize(strings.NewReader(text), 64<<10)}
	if got, err := l.Next(); err != nil || string(got) != "first" {
		t.Fatalf("first: %q %v", got, err)
	}
	if _, err := l.Next(); !errors.Is(err, ErrLineTooLong) || l.n != 2 {
		t.Fatalf("the long line: %v, at %d", err, l.n)
	}
	if got, err := l.Next(); err != nil || string(got) != "last" || l.n != 3 {
		t.Fatalf("last: %q %v", got, err)
	}
	if l.pos != int64(len(text)) {
		t.Errorf("bytes read: %d of %d", l.pos, len(text))
	}
	if _, err := l.Next(); !errors.Is(err, io.EOF) {
		t.Errorf("after the last: %v", err)
	}
}
