// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package googletest

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// Drive is a Google Drive in memory: Opens names the files each access
// token opens; a token it does not know is refused, as a revoked grant.
type Drive struct {
	mu    sync.Mutex
	Files map[string]google.DriveFile
	// Texts are the files' content and type, as the tool exports them.
	Texts map[string]DriveContent
	Opens map[string][]string
	Moved []string
}

// DriveContent is a file's content and its type.
type DriveContent struct {
	Body []byte
	Mime string
}

// NewDrive is a Drive with a document "offer" and a shared drive's
// spreadsheet "prices".
func NewDrive() *Drive {
	at := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	return &Drive{
		Files: map[string]google.DriveFile{
			"offer": {
				ID: "offer", Name: "Offer ACME", MimeType: "application/vnd.google-apps.document",
				Link: "https://docs.google.com/document/d/offer/edit", Owner: "Bob", Modified: at,
			},
			"prices": {
				ID: "prices", Name: "Prices", MimeType: "application/vnd.google-apps.spreadsheet",
				Link: "https://docs.google.com/spreadsheets/d/prices/edit", Shared: true, Modified: at,
			},
		},
		Texts: map[string]DriveContent{
			"offer":  {Body: []byte("The offer for ACME: 10 EUR"), Mime: "text/plain"},
			"prices": {Body: []byte("item,price\nseat,10\n"), Mime: "text/csv"},
		},
		Opens: map[string][]string{},
	}
}

func (d *Drive) opened(access, id string) (google.DriveFile, error) {
	ids, ok := d.Opens[access]
	if !ok {
		return google.DriveFile{}, google.ErrGrantRefused
	}
	if !slices.Contains(ids, id) {
		return google.DriveFile{}, google.ErrNotFound
	}
	return d.Files[id], nil
}

// SearchFiles implements google.Drive: the files the token opens whose
// name or text holds query.
func (d *Drive) SearchFiles(_ context.Context, access, query string, limit int) ([]google.DriveFile, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	ids, ok := d.Opens[access]
	if !ok {
		return nil, google.ErrGrantRefused
	}
	var out []google.DriveFile
	for _, id := range slices.Sorted(slices.Values(ids)) {
		q := strings.ToLower(query)
		if strings.Contains(strings.ToLower(d.Files[id].Name), q) || strings.Contains(strings.ToLower(string(d.Texts[id].Body)), q) {
			out = append(out, d.Files[id])
		}
	}
	return out[:min(len(out), limit)], nil
}

// File implements google.Drive.
func (d *Drive) File(_ context.Context, access, id string) (google.DriveFile, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.opened(access, id)
}

// Content implements google.Drive.
func (d *Drive) Content(_ context.Context, access string, f google.DriveFile) ([]byte, string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, err := d.opened(access, f.ID); err != nil {
		return nil, "", err
	}
	c := d.Texts[f.ID]
	return c.Body, c.Mime, nil
}

// CreateFile implements google.DriveWriter: a file the token opens from
// then on, its text kept as its content.
func (d *Drive) CreateFile(_ context.Context, access string, f google.NewDriveFile) (google.DriveFile, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, ok := d.Opens[access]; !ok {
		return google.DriveFile{}, google.ErrGrantRefused
	}
	id := fmt.Sprintf("new%d", len(d.Files))
	file := google.DriveFile{ID: id, Name: f.Name, MimeType: "kind/" + string(f.Kind), Link: "https://drive.google.com/file/d/" + id}
	d.Files[id], d.Texts[id] = file, DriveContent{Body: []byte(f.Text), Mime: "text/plain"}
	d.Opens[access] = append(d.Opens[access], id)
	return file, nil
}

// UpdateFile implements google.DriveWriter; Moved records the folders
// files were moved into.
func (d *Drive) UpdateFile(_ context.Context, access string, f google.DriveFile, ch google.DriveFileChange) (google.DriveFile, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	file, err := d.opened(access, f.ID)
	if err != nil {
		return google.DriveFile{}, err
	}
	if ch.Name != nil {
		file.Name = *ch.Name
	}
	if ch.Text != nil {
		d.Texts[f.ID] = DriveContent{Body: []byte(*ch.Text), Mime: d.Texts[f.ID].Mime}
	}
	if ch.ParentID != "" {
		d.Moved = append(d.Moved, f.ID+">"+ch.ParentID)
	}
	d.Files[f.ID] = file
	return file, nil
}

var _ google.Drive = (*Drive)(nil)
