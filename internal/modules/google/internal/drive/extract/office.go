// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package extract

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
)

// The bounds of an Office file's reading, whatever it claims: the parts
// opened, and the bytes inflated of all of them together plus each
// shared string a cell repeats, so a zip of many small parts or a sheet
// that names one long string many times costs no more than one part.
const (
	maxParts    = 500
	maxInflated = 32 << 20
	// stringCost is what a shared string takes in memory beside its bytes.
	stringCost = 16
)

// officeParts are the parts of each Office kind that hold its text.
var officeParts = map[Kind]func(name string) bool{
	DOCX: func(n string) bool { return n == "word/document.xml" },
	PPTX: func(n string) bool { return strings.HasPrefix(n, "ppt/slides/slide") && path.Ext(n) == ".xml" },
	XLSX: func(n string) bool { return strings.HasPrefix(n, "xl/worksheets/sheet") && path.Ext(n) == ".xml" },
}

// errSpent ends a walk whose text or budget is spent.
var errSpent = errors.New("extract: spent")

// officeText is the text of an Office file's parts that hold it, in their
// order: the character data of their XML, a paragraph, row or cell per
// line or column; a spreadsheet's shared strings stand in its cells. It
// stops at maxBytes of text or when its budget is spent, and the bool says
// that there was more.
func officeText(ctx context.Context, content []byte, kind Kind, maxBytes int) (string, bool, error) {
	return officeWithin(ctx, content, kind, maxBytes, maxInflated)
}

// officeWithin is officeText within a budget of inflated bytes.
func officeWithin(ctx context.Context, content []byte, kind Kind, maxBytes int, inflated int64) (string, bool, error) {
	z, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return "", false, err
	}
	r := &partReader{ctx: ctx, left: inflated, maxBytes: maxBytes}
	if kind == XLSX {
		if err := r.sharedStrings(z); err != nil {
			return "", false, err
		}
	}
	files := slices.Clone(z.File)
	slices.SortFunc(files, func(a, b *zip.File) int { return naturalCompare(a.Name, b.Name) })
	var b strings.Builder
	for _, f := range files {
		if !officeParts[kind](f.Name) {
			continue
		}
		if err := r.text(f, &b); errors.Is(err, errSpent) {
			r.cut = true
			break
		} else if err != nil {
			return "", false, err
		}
	}
	return b.String(), r.cut, nil
}

// partReader reads an Office file's parts within one budget of parts and
// bytes.
type partReader struct {
	ctx      context.Context
	left     int64
	parts    int
	maxBytes int
	shared   []string
	// cut says that something of the file was not read.
	cut bool
}

// open opens a part, read until left is spent, refusing one past the
// parts' bound.
func (r *partReader) open(f *zip.File, left *int64) (*xml.Decoder, func(), error) {
	if err := r.ctx.Err(); err != nil {
		return nil, nil, err
	}
	if r.parts++; r.parts > maxParts || *left <= 0 {
		return nil, nil, errSpent
	}
	rc, err := f.Open()
	if err != nil {
		return nil, nil, err
	}
	return xml.NewDecoder(&budget{r: rc, left: left}), func() { _ = rc.Close() }, nil
}

// sharedStrings reads a spreadsheet's strings its cells name by index,
// as many as half the budget holds, with what each costs in memory: its
// cells are still read.
func (r *partReader) sharedStrings(z *zip.Reader) error {
	i := slices.IndexFunc(z.File, func(f *zip.File) bool { return f.Name == "xl/sharedStrings.xml" })
	if i < 0 {
		return nil
	}
	half := r.left / 2
	left := half
	defer func() { r.left -= half - max(left, 0) }()
	d, done, err := r.open(z.File[i], &left)
	if err != nil {
		return err
	}
	defer done()
	var b bytes.Buffer
	err = walk(d, func(tok xml.Token) error {
		switch t := tok.(type) {
		case xml.CharData:
			b.Write(t)
		case xml.EndElement:
			if t.Name.Local == "si" {
				r.shared = append(r.shared, b.String())
				b.Reset()
				left -= stringCost
			}
		}
		return nil
	})
	if errors.Is(err, errSpent) {
		r.cut = true
		return nil
	}
	return err
}

// text writes a part's character data, a line for each paragraph or row,
// a tab after each cell; a cell of a shared string shows the string,
// whose every copy is charged to the budget. It ends with errSpent once
// the text passes maxBytes or the budget is spent.
func (r *partReader) text(f *zip.File, b *strings.Builder) error {
	d, done, err := r.open(f, &r.left)
	if err != nil {
		return err
	}
	defer done()
	shared := false
	return walk(d, func(tok xml.Token) error {
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "c" {
				shared = slices.ContainsFunc(t.Attr, func(a xml.Attr) bool { return a.Name.Local == "t" && a.Value == "s" })
			}
		case xml.CharData:
			if !shared {
				b.Write(t)
				break
			}
			// A number no string was read for stays out: it would pass for
			// the cell's value.
			if n, err := strconv.Atoi(strings.TrimSpace(string(t))); err == nil && n >= 0 && n < len(r.shared) {
				r.left -= int64(len(r.shared[n]))
				b.WriteString(r.shared[n])
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "p", "row":
				b.WriteByte('\n')
			case "c", "tab":
				b.WriteByte('\t')
			}
		}
		if b.Len() > r.maxBytes || r.left <= 0 {
			return errSpent
		}
		return nil
	})
}

// walk hands each token of d to fn until its end or fn's error.
func walk(d *xml.Decoder, fn func(xml.Token) error) error {
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := fn(tok); err != nil {
			return err
		}
	}
}

// budget reads until the bytes left of all parts are spent.
type budget struct {
	r    io.Reader
	left *int64
}

func (b *budget) Read(p []byte) (int, error) {
	if *b.left <= 0 {
		return 0, errSpent // no io.EOF: a part cut short is no broken one
	}
	n, err := b.r.Read(p[:min(int64(len(p)), *b.left)])
	*b.left -= int64(n)
	return n, err
}

// naturalCompare orders slide2 before slide10.
func naturalCompare(a, b string) int {
	if len(a) != len(b) {
		return len(a) - len(b)
	}
	return strings.Compare(a, b)
}
