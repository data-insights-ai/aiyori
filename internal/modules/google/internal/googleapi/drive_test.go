// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package googleapi_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/egress/egresstest"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/googleapi"
)

// fakeDrive answers as Google Drive does: the token "access" opens the
// file "doc".
func fakeDrive(t *testing.T) *googleapi.Client {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /drive/v3/files", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Header.Get("Authorization") != "Bearer access" || q.Get("corpora") != "allDrives" ||
			q.Get("q") != `fullText contains 'offer' and fullText contains 'O\'Brien' and trashed = false` {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = fmt.Fprint(w, `{"files":[{"id":"doc","name":"Offer","mimeType":"application/vnd.google-apps.document",
			"webViewLink":"https://docs.google.com/document/d/doc/edit",
			"modifiedTime":"2026-11-30T10:00:00Z","owners":[{"displayName":"Bob"}],"driveId":"shared1"}]}`)
	})
	mux.HandleFunc("GET /drive/v3/files/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") != "doc" || r.Header.Get("Authorization") != "Bearer access" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = fmt.Fprint(w, `{"id":"doc","name":"Offer","mimeType":"application/vnd.google-apps.document","owners":[{"emailAddress":"bob@example.org"}]}`)
	})
	mux.HandleFunc("GET /drive/v3/files/{id}/export", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("mimeType") != "text/plain" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = fmt.Fprint(w, "The offer: 10 EUR")
	})
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	h := egresstest.To(srv).Google(googleapi.Timeout, googleapi.MaxAnswer)
	return googleapi.New(h, googleapi.WithBase(srv.URL))
}

// Drive searches every drive by the words' full text, shows a file's card
// and exports a Google file as text, fetching none without text or too
// large; a file the token cannot open is not found.
func TestDriveSearchesAndReadsThePersonsFiles(t *testing.T) {
	c := fakeDrive(t)
	files, err := c.SearchFiles(t.Context(), "access", "offer O'Brien", 10)
	if err != nil || len(files) != 1 || files[0].Owner != "Bob" || !files[0].Shared || files[0].Link == "" {
		t.Fatalf("%+v %v", files, err)
	}
	f, err := c.File(t.Context(), "access", "doc")
	if err != nil || f.Owner != "bob@example.org" {
		t.Fatalf("%+v %v", f, err)
	}
	content, mime, err := c.Content(t.Context(), "access", f)
	if err != nil || mime != "text/plain" || string(content) != "The offer: 10 EUR" {
		t.Fatalf("%q %s %v", content, mime, err)
	}
	// Neither a folder nor a video larger than what is read is fetched.
	_, _, err = c.Content(t.Context(), "access", google.DriveFile{ID: "folder", MimeType: "application/vnd.google-apps.folder"})
	if !errors.Is(err, google.ErrNoText) {
		t.Errorf("a folder: %v", err)
	}
	_, _, err = c.Content(t.Context(), "access", google.DriveFile{ID: "video", MimeType: "application/pdf", Size: googleapi.MaxFileBytes + 1})
	if !errors.Is(err, google.ErrTooLarge) {
		t.Errorf("a large file: %v", err)
	}
	if _, err := c.File(t.Context(), "access", "secret"); !errors.Is(err, google.ErrNotFound) {
		t.Errorf("a file the person cannot open: %v", err)
	}
}
