// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package documents is a person's Google Docs, Sheets and Slides read and
// edited by their structure in their name, through their own connection
// with the access documents (never the organization's): a document's
// paragraphs with their indexes, a spreadsheet's ranges, a presentation's
// slides and shapes (service.go), the edits of each (edit.go), and the
// tools their assistant uses (tools.go). Nothing of a file is stored.
package documents

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/connections"
)

// Kind is what a file is: a document, a spreadsheet or a presentation.
type Kind string

// The kinds.
const (
	KindDocument     Kind = "document"
	KindSpreadsheet  Kind = "spreadsheet"
	KindPresentation Kind = "presentation"
)

// links are where a file of each kind opens.
var links = map[Kind]string{
	KindDocument: "https://docs.google.com/document/d/", KindSpreadsheet: "https://docs.google.com/spreadsheets/d/",
	KindPresentation: "https://docs.google.com/presentation/d/",
}

// MaxText is the most characters of a file's text given, MaxCells the
// most cells of a spreadsheet's ranges.
const (
	MaxText  = 200_000
	MaxCells = 10_000
)

// ErrNotConnected: none of the person's accounts lets Aiyori edit their
// documents.
var ErrNotConnected = fmt.Errorf("%w: connect your Google account with editing documents under Settings → Connectors first", google.ErrConflict)

// fileID is the form of a Google file's id.
var fileID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,200}$`)

// Service reads and edits the people's documents on the module's facade.
type Service struct {
	*google.Service
	conns *connections.Service
}

// NewService returns the part on the facade and the connections.
func NewService(core *google.Service, conns *connections.Service) *Service {
	return &Service{Service: core, conns: conns}
}

// File is a file as read: one of Document, Spreadsheet and Presentation,
// its link, the account read, and whether its text was cut at MaxText (or
// its cells at MaxCells).
type File struct {
	Account      string
	Kind         Kind
	Link         string
	Document     *google.Document
	Spreadsheet  *google.Spreadsheet
	Presentation *google.Presentation
	Cut          bool
}

// ReadOf reads person's file id of kind in account (their first that may
// edit documents when empty); ranges are a spreadsheet's to read.
func (s *Service) ReadOf(ctx context.Context, person uuid.UUID, account string, kind Kind, id string, ranges []string) (File, error) {
	id = google.DriveFileIDOf(id)
	if err := checkFile(kind, id); err != nil {
		return File{}, err
	}
	if len(ranges) > 10 || slices.ContainsFunc(ranges, func(r string) bool { return r == "" || utf8.RuneCountInString(r) > 200 }) {
		return File{}, google.Invalid("ranges", "at most 10 ranges in A1 notation of at most 200 characters")
	}
	out := File{Kind: kind, Link: links[kind] + id + "/edit"}
	err := s.with(ctx, person, account, func(d google.Documents, access, acct string) (err error) {
		out.Account = acct
		switch kind {
		case KindDocument:
			var doc google.Document
			doc, err = d.Document(ctx, access, id)
			out.Document, out.Cut = cutDocument(doc)
		case KindSpreadsheet:
			var sheet google.Spreadsheet
			sheet, err = d.Spreadsheet(ctx, access, id, ranges)
			out.Spreadsheet, out.Cut = cutSheet(sheet)
		default:
			var p google.Presentation
			p, err = d.Presentation(ctx, access, id)
			out.Presentation, out.Cut = cutSlides(p)
		}
		return err
	})
	return out, err
}

// with runs fn with the person's own connection to account that may edit
// documents, at the first tool that has them.
func (s *Service) with(ctx context.Context, person uuid.UUID, account string, fn func(d google.Documents, access, account string) error) error {
	if s.Documents == nil {
		return ErrNotConnected
	}
	c, err := s.conns.Connection(ctx, person, account, google.AccessDocuments)
	if errors.Is(err, google.ErrNotConnected) {
		return ErrNotConnected
	}
	if err != nil {
		return err
	}
	access, err := s.conns.Access(ctx, c)
	if err != nil {
		return err
	}
	err = fn(s.Documents, access, c.Account)
	if errors.Is(err, google.ErrGrantRefused) {
		return google.ErrNotConnected
	}
	return err
}

func checkFile(kind Kind, id string) error {
	if _, ok := links[kind]; !ok {
		return google.Invalid("kind", "document, spreadsheet or presentation")
	}
	if !fileID.MatchString(id) {
		return google.Invalid("fileId", "a Google file's id or link")
	}
	return nil
}

// cutDocument keeps the blocks whose text fits MaxText in all.
func cutDocument(d google.Document) (*google.Document, bool) {
	left := MaxText
	for i, b := range d.Blocks {
		if left -= utf8.RuneCountInString(b.Text); left < 0 {
			d.Blocks = d.Blocks[:i]
			return &d, true
		}
	}
	return &d, false
}

// cutSheet keeps the rows whose cells fit MaxCells in all.
func cutSheet(s google.Spreadsheet) (*google.Spreadsheet, bool) {
	left := MaxCells
	for i, r := range s.Ranges {
		for j, row := range r.Values {
			if left -= len(row); left < 0 {
				s.Ranges[i].Values = r.Values[:j]
				s.Ranges = s.Ranges[:i+1]
				return &s, true
			}
		}
	}
	return &s, false
}

// cutSlides keeps the slides whose text fits MaxText in all.
func cutSlides(p google.Presentation) (*google.Presentation, bool) {
	left := MaxText
	for i, sl := range p.Slides {
		for _, e := range sl.Elements {
			left -= utf8.RuneCountInString(e.Text)
		}
		if left < 0 {
			p.Slides = p.Slides[:i]
			return &p, true
		}
	}
	return &p, false
}
