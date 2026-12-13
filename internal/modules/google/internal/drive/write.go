// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package drive

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// The bounds of what a person writes into their Drive.
const (
	maxName = 255
	// MaxWriteText is the most characters of a file's text written at once.
	MaxWriteText = 1_000_000
)

// ErrNoWrite: none of the person's accounts lets Aiyori change their
// Drive; reading Drive alone never does.
var ErrNoWrite = fmt.Errorf("%w: connect your Google account with changing your Drive files under Settings → Connectors first", google.ErrConflict)

// NewFile is a file a person creates in one of their accounts (their
// first that may change Drive when empty).
type NewFile struct {
	Account string
	google.NewDriveFile
}

// FileChange is a change of one of a person's files.
type FileChange struct {
	Account string
	FileID  string
	google.DriveFileChange
}

// Written is a file as a change left it, and the account it is in.
type Written struct {
	Account string
	File    google.DriveFile
}

// CreateFile creates a file in the writer's Drive, audited by its id and
// kind, never its name or text.
func (s *Service) CreateFile(ctx context.Context, w google.Writer, in NewFile) (Written, error) {
	in.ParentID = google.DriveFileIDOf(in.ParentID)
	if err := checkName(&in.Name, true); err != nil {
		return Written{}, err
	}
	if err := checkWrite(in.ParentID, &in.Text); err != nil {
		return Written{}, err
	}
	return s.write(ctx, writeRequest{
		writer: w, account: in.Account, action: audit.DriveFileCreated,
		change: func(at writeTarget) (google.DriveFile, map[string]string, error) {
			f, err := at.drive.CreateFile(ctx, at.access, in.NewDriveFile)
			return f, map[string]string{"kind": string(in.Kind), "formulas": strconv.FormatBool(in.Formulas)}, err
		},
	})
}

// UpdateFile renames, moves or replaces the content of one of the
// writer's files, audited by what it changed.
func (s *Service) UpdateFile(ctx context.Context, w google.Writer, in FileChange) (Written, error) {
	in.FileID, in.ParentID = google.DriveFileIDOf(in.FileID), google.DriveFileIDOf(in.ParentID)
	if err := checkID(in.FileID); err != nil {
		return Written{}, err
	}
	if in.Name == nil && in.ParentID == "" && in.Text == nil {
		return Written{}, google.Invalid("name, parentId or text", "at least one")
	}
	if in.Name != nil {
		if err := checkName(in.Name, true); err != nil {
			return Written{}, err
		}
	}
	if err := checkWrite(in.ParentID, in.Text); err != nil {
		return Written{}, err
	}
	return s.write(ctx, writeRequest{
		writer: w, account: in.Account, action: audit.DriveFileUpdated,
		change: func(at writeTarget) (google.DriveFile, map[string]string, error) {
			f, err := s.Drive.File(ctx, at.access, in.FileID)
			if err != nil {
				return google.DriveFile{}, nil, err
			}
			f, err = at.drive.UpdateFile(ctx, at.access, f, in.DriveFileChange)
			return f, map[string]string{
				"renamed": strconv.FormatBool(in.Name != nil), "moved": strconv.FormatBool(in.ParentID != ""), "content": strconv.FormatBool(in.Text != nil),
			}, err
		},
	})
}

// writeRequest is one change of a writer's Drive in one of their accounts
// (their first that may change Drive when empty), audited as action;
// change returns the file as it left it and the audit's details.
type writeRequest struct {
	writer  google.Writer
	account string
	action  audit.Action
	change  func(at writeTarget) (google.DriveFile, map[string]string, error)
}

// writeTarget is where a change runs: the Drive and the writer's access
// token there.
type writeTarget struct {
	drive  google.DriveWriter
	access string
}

// write runs r.change with the writer's own connection to the account that
// may change Drive, at the first tool that writes, and audits it.
func (s *Service) write(ctx context.Context, r writeRequest) (Written, error) {
	w := r.writer
	if err := s.CheckPerson(ctx, w); err != nil {
		return Written{}, err
	}
	if s.DriveWriter == nil {
		return Written{}, ErrNoWrite
	}
	c, err := s.conns.Connection(ctx, w.PersonID, r.account, google.AccessDriveWrite)
	if errors.Is(err, google.ErrNotConnected) {
		return Written{}, ErrNoWrite
	}
	if err != nil {
		return Written{}, err
	}
	access, err := s.conns.Access(ctx, c)
	if err != nil {
		return Written{}, err
	}
	f, details, err := r.change(writeTarget{drive: s.DriveWriter, access: access})
	if errors.Is(err, google.ErrGrantRefused) {
		return Written{}, google.ErrNotConnected
	}
	if err != nil {
		return Written{}, err
	}
	details["file"] = f.ID
	s.RecordWrite(ctx, w, r.action, "users/"+w.PersonID.String(), c.Account, details)
	return Written{Account: c.Account, File: f}, nil
}

// checkName trims a file's name and refuses an empty, a long one or one
// with control characters.
func checkName(name *string, required bool) error {
	*name = strings.TrimSpace(*name)
	if *name == "" && !required {
		return nil
	}
	if *name == "" || utf8.RuneCountInString(*name) > maxName || strings.ContainsFunc(*name, unicode.IsControl) {
		return google.Invalid("name", fmt.Sprintf("1 to %d characters, no control characters", maxName))
	}
	return nil
}

// checkWrite checks a folder's id and a text's length.
func checkWrite(parentID string, text *string) error {
	if parentID != "" {
		if err := checkID(parentID); err != nil {
			return google.Invalid("parentId", "a Google Drive folder's id or link")
		}
	}
	if text != nil && utf8.RuneCountInString(*text) > MaxWriteText {
		return google.Invalid("text", fmt.Sprintf("at most %d characters", MaxWriteText))
	}
	return nil
}
