// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package drive is the files a person can open in Google Drive, read in
// their name through their own connection that holds Drive. It searches them, shows one's card and reads its
// text (service.go, text.go), and offers the tools the person's assistant
// reads them with (tools.go). Nothing of a file is stored.
package drive

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/connections"
)

// MaxResults is the most files a search answers with.
const MaxResults = 25

// maxQuery bounds a search, in characters.
const maxQuery = 200

// Service reads the people's Drive on the module's facade.
type Service struct {
	*google.Service
	conns *connections.Service
	ex    Extractor
}

// NewService returns the part on the facade and the people's connections;
// ex reads PDFs and Office files (nil reads none).
func NewService(core *google.Service, conns *connections.Service, ex Extractor) *Service {
	return &Service{Service: core, conns: conns, ex: ex}
}

// File is a file with its text, cut at MaxText (Cut).
type File struct {
	google.DriveFile
	Text string
	Cut  bool
	// Account is the person's account it was read in.
	Account string
}

// Found is what a search found, and the account it searched.
type Found struct {
	Account string
	Files   []google.DriveFile
}

// reader is a person's Drive at one tool with a token in their name, the
// account it is for.
type reader struct {
	drive   google.Drive
	access  string
	account string
}

// Search finds files the caller can open whose name or text holds query;
// an empty query lists the most recently changed. account picks one of
// the caller's accounts, their first with Drive when empty.
func (s *Service) Search(ctx context.Context, account, query string) (Found, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Found{}, err
	}
	return s.SearchOf(ctx, p.UserID, account, query, MaxResults)
}

// SearchOf is Search for person, for their assistant.
func (s *Service) SearchOf(ctx context.Context, person uuid.UUID, account, query string, limit int) (Found, error) {
	if utf8.RuneCountInString(query) > maxQuery {
		return Found{}, google.Invalid("q", "at most 200 characters")
	}
	var out Found
	err := s.read(ctx, person, account, func(r reader) (err error) {
		out.Account = r.account
		out.Files, err = r.drive.SearchFiles(ctx, r.access, strings.TrimSpace(query), min(max(limit, 1), MaxResults))
		return err
	})
	return out, err
}

// File is a file's card, for the caller; ErrNotFound when they cannot
// open it.
func (s *Service) File(ctx context.Context, id string) (google.DriveFile, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return google.DriveFile{}, err
	}
	if err := checkID(id); err != nil {
		return google.DriveFile{}, err
	}
	var out google.DriveFile
	err = s.read(ctx, p.UserID, "", func(r reader) (err error) {
		out, err = r.drive.File(ctx, r.access, id)
		return err
	})
	return out, err
}

// Read is a file's text, for the caller, in account (as Search).
func (s *Service) Read(ctx context.Context, account, id string) (File, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return File{}, err
	}
	return s.ReadOf(ctx, p.UserID, account, id)
}

// noText refuses a file whose text Aiyori does not read.
var noText = google.Invalid("fileId", "a file with text: a document, spreadsheet, presentation, PDF, Office or text file")

// ReadOf is Read for person, for their assistant. A file whose type has
// no text is ErrInvalidInput.
func (s *Service) ReadOf(ctx context.Context, person uuid.UUID, account, id string) (File, error) {
	if err := checkID(id); err != nil {
		return File{}, err
	}
	var out File
	err := s.read(ctx, person, account, func(r reader) error {
		out.Account = r.account
		f, err := r.drive.File(ctx, r.access, id)
		if err != nil {
			return err
		}
		if !Readable(f.MimeType) {
			return noText
		}
		content, mime, err := r.drive.Content(ctx, r.access, f)
		if errors.Is(err, google.ErrTooLarge) {
			return google.Invalid("fileId", "a file of at most 10 MiB")
		}
		if err != nil {
			return err
		}
		out.DriveFile = f
		out.Text, out.Cut, err = TextOf(ctx, content, mime, s.ex)
		if errors.Is(err, errUnreadable) || errors.Is(err, google.ErrNoText) {
			return noText
		}
		return err
	})
	return out, err
}

// Connected says whether one of the person's own connections holds Drive
// at a tool that has it.
func (s *Service) Connected(ctx context.Context, person uuid.UUID) (bool, error) {
	if s.Drive == nil {
		return false, nil
	}
	return s.conns.Grants(ctx, person, google.AccessDrive)
}

// read runs fn on the person's Drive at the first tool they connected
// for it: their own connection to account (their first with Drive, when
// empty).
func (s *Service) read(ctx context.Context, person uuid.UUID, account string, fn func(reader) error) error {
	if s.Drive == nil {
		return google.ErrNoDrive
	}
	r, ok, err := s.readerAt(ctx, person, account)
	if err != nil {
		return err
	}
	if !ok {
		return google.ErrNoDrive
	}
	err = fn(r)
	if errors.Is(err, google.ErrGrantRefused) {
		return google.ErrNotConnected
	}
	return err
}

// readerAt is the person's Drive through their own grant, or none
// (connections.ReachFor).
func (s *Service) readerAt(ctx context.Context, person uuid.UUID, account string) (reader, bool, error) {
	r, ok, err := s.conns.ReachFor(ctx, person, google.AccessDrive, account)
	return reader{drive: s.Drive, access: r.Access, account: r.Account}, ok, err
}

// checkID refuses what is no Drive file id.
func checkID(id string) error {
	if id == "" || len(id) > 200 || strings.ContainsFunc(id, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' && r != '_'
	}) {
		return google.Invalid("fileId", "a Google Drive file id")
	}
	return nil
}
