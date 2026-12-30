// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package export

import (
	"encoding/base64"
	"io"
)

// base64Lines writes what fill writes as base64 in lines of 76.
func base64Lines(w io.Writer, fill func(io.Writer) error) error {
	lw := &lineWriter{w: w}
	enc := base64.NewEncoder(base64.StdEncoding, lw)
	if err := fill(enc); err != nil {
		return err
	}
	return enc.Close()
}

// lineWriter breaks a base64 stream into lines of 76 characters.
type lineWriter struct {
	w   io.Writer
	col int
}

func (l *lineWriter) Write(p []byte) (int, error) {
	n := 0
	for len(p) > 0 {
		if l.col == 76 {
			if _, err := io.WriteString(l.w, "\r\n"); err != nil {
				return n, err
			}
			l.col = 0
		}
		k := min(76-l.col, len(p))
		if _, err := l.w.Write(p[:k]); err != nil {
			return n, err
		}
		l.col, n, p = l.col+k, n+k, p[k:]
	}
	return n, nil
}
