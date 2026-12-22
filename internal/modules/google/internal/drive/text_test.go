// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package drive

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/drive/extract"
)

// extractor answers as the role: the kind and the content.
type extractor struct{}

func (extractor) Text(_ context.Context, content []byte, kind extract.Kind, _ int) (string, bool, error) {
	return string(kind) + ":" + string(content), strings.HasPrefix(string(content), "part of"), nil
}

// Text files are read as they are and cut at MaxText; PDFs and Office
// files go to the extractor, none without it, which says itself where it
// stopped; other types have no text.
func TestTheTextOfAFile(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", MaxText+5)
	if text, cut, err := TextOf(t.Context(), []byte(long), "text/plain", nil); err != nil || !cut || len(text) != MaxText {
		t.Errorf("long text: %d %v %v", len(text), cut, err)
	}
	if _, _, err := TextOf(t.Context(), []byte{1, 2}, "image/png", extractor{}); !errors.Is(err, errUnreadable) {
		t.Errorf("an image: %v", err)
	}
	if _, _, err := TextOf(t.Context(), []byte("%PDF"), "application/pdf", nil); !errors.Is(err, errUnreadable) {
		t.Errorf("a PDF without its reader: %v", err)
	}
	sheet := "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	text, cut, err := TextOf(t.Context(), []byte("zip"), sheet, extractor{})
	if err != nil || cut || text != "xlsx:zip" {
		t.Errorf("xlsx %q %v %v", text, cut, err)
	}
	text, cut, err = TextOf(t.Context(), []byte("part of a zip"), sheet, extractor{})
	if err != nil || !cut || text != "xlsx:part of a zip" {
		t.Errorf("a part of an xlsx %q %v %v", text, cut, err)
	}
	if !Readable(sheet) || !Readable("application/pdf") || Readable("application/zip") {
		t.Error("readable")
	}
}
