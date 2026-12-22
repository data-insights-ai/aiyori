// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package extract

import (
	"bytes"
	"context"
	"strings"

	"github.com/ledongthuc/pdf"
)

// pdfText is a PDF's text page by page, at most maxBytes of it and
// MaxPages pages; a page it cannot read is left out. The bool says that
// the file has pages that were not read.
func pdfText(ctx context.Context, content []byte, maxBytes int) (string, bool, error) {
	r, err := pdf.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return "", false, err
	}
	var b strings.Builder
	pages := r.NumPage()
	cut := pages > MaxPages
	for i := 1; i <= min(pages, MaxPages); i++ {
		if b.Len() >= maxBytes {
			cut = true
			break
		}
		if err := ctx.Err(); err != nil {
			return "", false, err
		}
		p := r.Page(i)
		if p.V.IsNull() {
			continue
		}
		text, err := p.GetPlainText(nil)
		if err != nil {
			cut = true // a page it cannot read; the others still count
			continue
		}
		b.WriteString(text)
		b.WriteByte('\n')
	}
	return b.String(), cut, nil
}
