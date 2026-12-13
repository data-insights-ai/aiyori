// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package googleapi_test

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/egress/egresstest"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/googleapi"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/mymail"
)

// The largest file the module reads passes the egress client it is
// built on: a Drive file of MaxFileBytes and a mail's attachment of
// mymail.MaxAttachment, which Gmail sends in base64 inside JSON.
func TestTheLargestFilesPassTheEgressClient(t *testing.T) {
	file := bytes.Repeat([]byte("a"), googleapi.MaxFileBytes)
	attachment := bytes.Repeat([]byte("b"), mymail.MaxAttachment)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /drive/v3/files/{id}", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(file) })
	mux.HandleFunc("GET /gmail/v1/users/{user}/messages/{mail}/attachments/{id}", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"data":%q}`, base64.URLEncoding.EncodeToString(attachment))
	})
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	out := egresstest.To(srv)
	c := googleapi.New(out.Google(googleapi.Timeout, googleapi.MaxAnswer), googleapi.WithBase(srv.URL))

	got, _, err := c.Content(t.Context(), "access", google.DriveFile{ID: "report", MimeType: "application/pdf", Size: googleapi.MaxFileBytes})
	if err != nil || len(got) != len(file) {
		t.Errorf("a Drive file of %d bytes: %d bytes, %v", len(file), len(got), err)
	}
	got, err = c.MailAttachment(t.Context(), "access", "me", "m1", "a1")
	if err != nil || len(got) != len(attachment) {
		t.Errorf("an attachment of %d bytes: %d bytes, %v", len(attachment), len(got), err)
	}
}
