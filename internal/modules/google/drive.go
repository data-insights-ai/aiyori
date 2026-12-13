// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package google

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Drive reads the files a person can open at a tool with their access
// token (internal/google for Google Drive). A token the tool refuses is
// ErrGrantRefused; a file they cannot open is ErrNotFound.
type Drive interface {
	// SearchFiles finds up to limit files whose name or text holds query,
	// across the person's own, shared files and shared drives.
	SearchFiles(ctx context.Context, access, query string, limit int) ([]DriveFile, error)
	// File is one file's metadata.
	File(ctx context.Context, access, id string) (DriveFile, error)
	// Content is a file's content as text where the tool exports it
	// (Docs, Sheets, Slides), else as it is, with its media type;
	// ErrTooLarge past what is read.
	Content(ctx context.Context, access string, f DriveFile) ([]byte, string, error)
}

// DriveFile is a file in a person's Drive: what its card shows (icon,
// name, owner, last change) and where it opens.
type DriveFile struct {
	ID       string
	Name     string
	MimeType string
	Link     string
	Icon     string
	Owner    string
	Modified time.Time
	// Shared says it is in a shared drive.
	Shared bool
	// Size is its size in bytes, 0 for Google's own files, which have none.
	Size int64
}

// ErrNoDrive: the person has not connected Drive and the organization
// has not either; they connect it in the settings.
var ErrNoDrive = fmt.Errorf("%w: connect Google Drive in the settings first", ErrConflict)

// ErrNoText: a file of a type that has no text to read (a folder, a form,
// a video).
var ErrNoText = errors.New("google: the file has no text to read")

// ErrTooLarge: a file is larger than what is read of it.
var ErrTooLarge = errors.New("google: the file is too large to read")

// DriveWriter creates and changes files in a person's Drive with their
// access token (internal/google for Google Drive). A token the tool
// refuses is ErrGrantRefused; a file they cannot open is ErrNotFound.
type DriveWriter interface {
	CreateFile(ctx context.Context, access string, f NewDriveFile) (DriveFile, error)
	// UpdateFile writes what ch sets: a new name, another folder, the
	// content.
	UpdateFile(ctx context.Context, access string, f DriveFile, ch DriveFileChange) (DriveFile, error)
}

// DriveKind is what a new file is.
type DriveKind string

// The kinds of new files: Google's own, whose text the tool converts, a
// folder, and a plain text file.
const (
	DriveDocument     DriveKind = "document"
	DriveSpreadsheet  DriveKind = "spreadsheet"
	DrivePresentation DriveKind = "presentation"
	DriveFolder       DriveKind = "folder"
	DriveText         DriveKind = "text"
)

// NewDriveFile is a file a person creates: its name and kind, its text (a
// document's text, a spreadsheet's as CSV; none for a presentation or a
// folder) and the folder it goes into ("" for My Drive). Formulas enters a
// spreadsheet's cells as a person types them, so formulas run and can
// fetch URLs; an assistant's call with it always asks the person.
type NewDriveFile struct {
	Name     string
	Kind     DriveKind
	Text     string
	ParentID string
	Formulas bool
}

// DriveFileChange is what a change of a file sets: each field set (not
// nil, not empty) is written. ParentID moves it into that folder, out of
// those it was in; Text replaces its content (a document's text, a
// text file's text; a spreadsheet's changes with Documents).
type DriveFileChange struct {
	Name     *string
	ParentID string
	Text     *string
}

// ParseCSV reads a spreadsheet's CSV strictly (RFC 4180 quoting), as rows
// of cells written as they are: a tool's own import would convert them as
// a person's typing does, so a cell such as =IMAGE(...) would become a
// formula that fetches a URL.
func ParseCSV(text string) ([][]string, error) {
	r := csv.NewReader(strings.NewReader(text))
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil {
		return nil, Invalid("text", "CSV with RFC 4180 quoting")
	}
	return rows, nil
}
