// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package drive

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/drive/extract"
)

// MaxText bounds the text of a file handed on, in characters: about a
// long report, and what a model reads at once.
const MaxText = 200_000

// errUnreadable: a file of a type whose text Aiyori does not read
// (images, videos, archives), or one it could not read in its bounds.
var errUnreadable = errors.New("drive: no text can be read from this file")

// Extractor reads a PDF's or an Office file's text in a process of its
// own (extract.Runner): every parser of an untrusted file runs outside
// the api. The bool says that the file holds more than was read.
type Extractor interface {
	Text(ctx context.Context, content []byte, kind extract.Kind, maxBytes int) (string, bool, error)
}

// extracted are the types whose text the Extractor reads, by kind.
var extracted = map[string]extract.Kind{
	"application/pdf": extract.PDF,
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document":   extract.DOCX,
	"application/vnd.openxmlformats-officedocument.presentationml.presentation": extract.PPTX,
	"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":         extract.XLSX,
}

// Readable says whether a file of type mime has text Aiyori reads, before
// it is fetched: Google's own files (which Drive exports, or refuses),
// text, PDFs and Office files.
func Readable(mime string) bool {
	return strings.HasPrefix(mime, "application/vnd.google-apps.") || plain(mime) || extracted[mime] != ""
}

func plain(mime string) bool {
	return strings.HasPrefix(mime, "text/") || mime == "application/json" || mime == "image/svg+xml"
}

// TextOf is the text of a file's content of type mime, cut at MaxText or
// where the Extractor stopped; the bool says it was.
func TextOf(ctx context.Context, content []byte, mime string, ex Extractor) (string, bool, error) {
	var text string
	var cut bool
	var err error
	switch kind := extracted[mime]; {
	case plain(mime):
		text = string(content)
	case kind != "" && ex != nil:
		text, cut, err = ex.Text(ctx, content, kind, 4*MaxText)
	default:
		return "", false, errUnreadable
	}
	if err != nil {
		return "", false, errors.Join(errUnreadable, err)
	}
	text = strings.ToValidUTF8(text, "")
	if utf8.RuneCountInString(text) <= MaxText {
		return text, cut, nil
	}
	return string([]rune(text)[:MaxText]), true, nil
}
