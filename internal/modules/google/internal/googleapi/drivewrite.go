// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package googleapi

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// driveUpload is Google Drive's path for a file's content.
const driveUpload = "/upload/drive/v3/files"

// kindTypes are the media types a new file of each kind is, and its text
// is uploaded as ("" for none): Google converts a document's text into
// its own file. A spreadsheet is created empty and its CSV written
// through the Sheets API (fill), never converted by Drive.
var kindTypes = map[google.DriveKind][2]string{
	google.DriveDocument:     {"application/vnd.google-apps.document", "text/plain"},
	google.DriveSpreadsheet:  {"application/vnd.google-apps.spreadsheet", ""},
	google.DrivePresentation: {"application/vnd.google-apps.presentation", ""},
	google.DriveFolder:       {"application/vnd.google-apps.folder", ""},
	google.DriveText:         {"text/plain", "text/plain"},
}

// CreateFile implements google.DriveWriter: files.create, with its
// text as the content where its kind takes one.
func (c *Client) CreateFile(ctx context.Context, access string, f google.NewDriveFile) (google.DriveFile, error) {
	types, ok := kindTypes[f.Kind]
	if !ok {
		return google.DriveFile{}, google.Invalid("kind", "document, spreadsheet, presentation, folder or text")
	}
	meta := map[string]any{"name": f.Name, "mimeType": types[0]}
	if f.ParentID != "" {
		meta["parents"] = []string{f.ParentID}
	}
	q := url.Values{"supportsAllDrives": {"true"}, "fields": {fileFields}}
	var out file
	if f.Kind == google.DriveSpreadsheet {
		return c.createSheet(ctx, access, meta, q, f)
	}
	if types[1] == "" || f.Text == "" {
		body, err := json.Marshal(meta)
		if err != nil {
			return google.DriveFile{}, err
		}
		err = c.change(ctx, http.MethodPost, access, c.www+driveAPI+"?"+q.Encode(), body, &out)
		return out.shown(), err
	}
	q.Set("uploadType", "multipart")
	err := c.upload(ctx, http.MethodPost, access, c.www+driveUpload+"?"+q.Encode(), meta, types[1], f.Text, &out)
	return out.shown(), err
}

// createSheet creates an empty spreadsheet and writes its CSV's cells
// with the Sheets API, as they are unless f.Formulas (EditSpreadsheet):
// Drive's CSV import would turn a cell such as =IMAGE(...) into a
// formula that fetches a URL.
func (c *Client) createSheet(ctx context.Context, access string, meta map[string]any, q url.Values, f google.NewDriveFile) (google.DriveFile, error) {
	rows, err := google.ParseCSV(f.Text)
	if err != nil {
		return google.DriveFile{}, err
	}
	body, err := json.Marshal(meta)
	if err != nil {
		return google.DriveFile{}, err
	}
	var out file
	if err := c.change(ctx, http.MethodPost, access, c.www+driveAPI+"?"+q.Encode(), body, &out); err != nil || len(rows) == 0 {
		return out.shown(), err
	}
	width := 0
	for _, r := range rows {
		width = max(width, len(r))
	}
	set := google.SheetEdit{Op: google.EditSet, Range: fmt.Sprintf("A1:%s%d", column(width), len(rows)), Values: rows}
	if err := c.EditSpreadsheet(ctx, access, out.ID, []google.SheetEdit{set}, f.Formulas); err != nil {
		return out.shown(), fmt.Errorf("the spreadsheet %s was created empty: %w", out.ID, err)
	}
	return out.shown(), nil
}

// column is the letters of the n-th column in A1 notation (1 is A).
func column(n int) string {
	var b []byte
	for ; n > 0; n = (n - 1) / 26 {
		b = append([]byte{byte('A' + (n-1)%26)}, b...)
	}
	return string(b)
}

// textType is the media type a file's text replaces its content as,
// by the file's type: Google converts a document's text; a text file
// takes it as it is. A spreadsheet's values change with sheets_edit,
// never through Drive's conversion.
func textType(mimeType string) (string, bool) {
	switch {
	case mimeType == kindTypes[google.DriveDocument][0]:
		return "text/plain", true
	case strings.HasPrefix(mimeType, "text/"):
		return mimeType, true
	}
	return "", false
}

// UpdateFile implements google.DriveWriter: files.update with the new
// name and folder, and the content uploaded in the same request.
func (c *Client) UpdateFile(ctx context.Context, access string, f google.DriveFile, ch google.DriveFileChange) (google.DriveFile, error) {
	q := url.Values{"supportsAllDrives": {"true"}, "fields": {fileFields}}
	if ch.ParentID != "" {
		var at struct {
			Parents []string `json:"parents"`
		}
		if err := c.get(ctx, access, c.www+driveAPI+"/"+url.PathEscape(f.ID)+"?fields=parents&supportsAllDrives=true", &at); err != nil {
			return google.DriveFile{}, err
		}
		q.Set("addParents", ch.ParentID)
		q.Set("removeParents", strings.Join(at.Parents, ","))
	}
	meta := map[string]any{}
	if ch.Name != nil {
		meta["name"] = *ch.Name
	}
	var out file
	if ch.Text == nil {
		body, err := json.Marshal(meta)
		if err != nil {
			return google.DriveFile{}, err
		}
		err = c.change(ctx, http.MethodPatch, access, c.www+driveAPI+"/"+url.PathEscape(f.ID)+"?"+q.Encode(), body, &out)
		return out.shown(), err
	}
	media, ok := textType(f.MimeType)
	if !ok {
		return google.DriveFile{}, google.Invalid("text",
			"only for a Google document or a text file; edit a spreadsheet with sheets_edit, a presentation with slides_edit")
	}
	q.Set("uploadType", "multipart")
	err := c.upload(ctx, http.MethodPatch, access, c.www+driveUpload+"/"+url.PathEscape(f.ID)+"?"+q.Encode(), meta, media, *ch.Text, &out)
	return out.shown(), err
}

// upload sends meta and text as one multipart/related request, Drive's
// upload of a file with its metadata.
func (c *Client) upload(ctx context.Context, method, access, target string, meta map[string]any, media, text string, out any) error {
	metaJSON, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for _, part := range []struct {
		kind string
		body []byte
	}{{"application/json; charset=UTF-8", metaJSON}, {media + "; charset=UTF-8", []byte(text)}} {
		pw, err := w.CreatePart(textproto.MIMEHeader{"Content-Type": {part.kind}})
		if err != nil {
			return err
		}
		if _, err := pw.Write(part.body); err != nil {
			return err
		}
	}
	if err := w.Close(); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, target, &b)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("Content-Type", fmt.Sprintf("multipart/related; boundary=%s", w.Boundary()))
	return asInput(c.do(req, out))
}

var _ google.DriveWriter = (*Client)(nil)
