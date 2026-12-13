// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package googleapi

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// ScopeDrive reads every file the person can open in Google Drive: My
// Drive, files shared with them and shared drives. Google rates it as
// restricted.
const ScopeDrive = "https://www.googleapis.com/auth/drive.readonly"

// ScopeDriveWrite creates, changes, moves and renames files in the
// person's Drive, those they made and any they may edit. drive.file would
// reach only the files Aiyori made or the person opened with Google's
// picker, so an assistant could not work on the files they already have.
// Google rates it restricted, which needs no review for an Internal app,
// nor for an External one in production that stays unverified (at most
// 100 users, a warning at consent).
const ScopeDriveWrite = "https://www.googleapis.com/auth/drive"

// driveAPI is Google Drive's base path.
const driveAPI = "/drive/v3/files"

// fileFields are the fields of a file Aiyori reads.
const fileFields = "id,name,mimeType,webViewLink,iconLink,modifiedTime,size,owners(displayName,emailAddress),driveId"

// MaxFileBytes bounds a file read for its text.
const MaxFileBytes = 10 << 20

// exportAs is the text format each Google file type exports as.
var exportAs = map[string]string{
	"application/vnd.google-apps.document":     "text/plain",
	"application/vnd.google-apps.spreadsheet":  "text/csv",
	"application/vnd.google-apps.presentation": "text/plain",
	"application/vnd.google-apps.drawing":      "image/svg+xml",
}

// file is a file as Drive answers.
type file struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	MimeType string    `json:"mimeType"`
	Link     string    `json:"webViewLink"`
	Icon     string    `json:"iconLink"`
	Modified time.Time `json:"modifiedTime"`
	Size     string    `json:"size"`
	DriveID  string    `json:"driveId"`
	Owners   []struct {
		Name  string `json:"displayName"`
		Email string `json:"emailAddress"`
	} `json:"owners"`
}

func (f file) shown() google.DriveFile {
	out := google.DriveFile{ID: f.ID, Name: f.Name, MimeType: f.MimeType, Link: f.Link, Icon: f.Icon, Modified: f.Modified, Shared: f.DriveID != ""}
	out.Size, _ = strconv.ParseInt(f.Size, 10, 64)
	if len(f.Owners) > 0 {
		out.Owner = f.Owners[0].Name
		if out.Owner == "" {
			out.Owner = f.Owners[0].Email
		}
	}
	return out
}

// SearchFiles implements google.Drive: files whose name or text holds
// every word of query (Drive's fullText contains), across My Drive, shared
// files and shared drives, the most recently changed first.
func (c *Client) SearchFiles(ctx context.Context, access, query string, limit int) ([]google.DriveFile, error) {
	var terms []string
	for w := range strings.FieldsSeq(query) {
		terms = append(terms, "fullText contains '"+escapeQuery(w)+"'")
	}
	terms = append(terms, "trashed = false")
	q := url.Values{
		"q": {strings.Join(terms, " and ")}, "pageSize": {fmt.Sprint(limit)}, "fields": {"files(" + fileFields + ")"},
		"corpora": {"allDrives"}, "includeItemsFromAllDrives": {"true"}, "supportsAllDrives": {"true"},
	}
	if strings.TrimSpace(query) == "" {
		q.Set("orderBy", "modifiedTime desc")
	}
	var a struct {
		Files []file `json:"files"`
	}
	if err := c.get(ctx, access, c.www+driveAPI+"?"+q.Encode(), &a); err != nil {
		return nil, err
	}
	out := make([]google.DriveFile, len(a.Files))
	for i, f := range a.Files {
		out[i] = f.shown()
	}
	return out, nil
}

// escapeQuery escapes a word for Drive's query language.
func escapeQuery(s string) string {
	return strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(s)
}

// File implements google.Drive: a file's metadata, ErrNotFound when the
// person cannot open it.
func (c *Client) File(ctx context.Context, access, id string) (google.DriveFile, error) {
	var f file
	q := url.Values{"fields": {fileFields}, "supportsAllDrives": {"true"}}
	err := c.get(ctx, access, c.www+driveAPI+"/"+url.PathEscape(id)+"?"+q.Encode(), &f)
	return f.shown(), err
}

// Content implements google.Drive: a Google file exported as text, any
// other file as it is, up to MaxFileBytes; the second value is its type.
func (c *Client) Content(ctx context.Context, access string, f google.DriveFile) ([]byte, string, error) {
	target, mime := c.www+driveAPI+"/"+url.PathEscape(f.ID)+"?alt=media&supportsAllDrives=true", f.MimeType
	export, ok := exportAs[f.MimeType]
	switch {
	case ok:
		target, mime = c.www+driveAPI+"/"+url.PathEscape(f.ID)+"/export?mimeType="+url.QueryEscape(export), export
	case strings.HasPrefix(f.MimeType, "application/vnd.google-apps."):
		// A folder, form, shortcut or site: Google exports none of them.
		return nil, "", google.ErrNoText
	case f.Size > MaxFileBytes:
		return nil, "", google.ErrTooLarge
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Authorization", "Bearer "+access)
	resp, err := c.answered(req)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxFileBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", google.ErrUnavailable, err)
	}
	if len(body) > MaxFileBytes {
		return nil, "", google.ErrTooLarge
	}
	return body, mime, nil
}

var _ google.Drive = (*Client)(nil)
