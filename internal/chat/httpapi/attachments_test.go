// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

// upload sends raw bytes, claiming a type the server must ignore.
func (c *client) upload(channelID, name string, content []byte) *httptest.ResponseRecorder {
	c.t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost,
		"/api/v1/channels/"+channelID+"/attachments?name="+url.QueryEscape(name), bytes.NewReader(content))
	req.Header.Set("Content-Type", "image/png")
	rec := httptest.NewRecorder()
	c.handler.ServeHTTP(rec, req)
	return rec
}

// png is the smallest file HTTP's sniffing takes for a PNG.
var png = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")

func TestFilesOverHTTP(t *testing.T) {
	ada, bob := uuid.NewV7(), uuid.NewV7()
	c := newClient(t, chattest.Accounts{ada: true, bob: true})
	c.as = ada
	channel := decode[api.Channel](t, c.do(http.MethodPost, "/channels", map[string]string{"name": "general", "kind": "public"}))
	id := channel.Id.String()

	cases := map[string]struct {
		content     []byte
		contentType string
		disposition string
	}{
		"photo.png":  {png, "image/png", `inline; filename=photo.png`},
		"page.html":  {[]byte("<!DOCTYPE html><script>alert(1)</script>"), "text/html", `attachment; filename=page.html`},
		"logo.svg":   {[]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), "text/plain", `attachment; filename=logo.svg`},
		"Grüße.txt":  {[]byte("hello"), "text/plain", `attachment; filename*=utf-8''Gr%C3%BC%C3%9Fe.txt`},
		"report.bin": {[]byte{0, 1, 2, 3}, "application/octet-stream", `attachment; filename=report.bin`},
	}
	var ids []string
	for name, want := range cases {
		rec := c.upload(id, name, want.content)
		if rec.Code != http.StatusCreated {
			t.Fatalf("upload %s: %d %s", name, rec.Code, rec.Body)
		}
		a := decode[api.Attachment](t, rec)
		if a.ContentType != want.contentType || a.Inline != (want.contentType == "image/png") || a.MessageId != nil {
			t.Errorf("%s: %+v", name, a)
		}
		ids = append(ids, a.Id.String())
		got := c.do(http.MethodGet, "/attachments/"+a.Id.String()+"/content", nil)
		h := got.Header()
		if got.Code != http.StatusOK || !bytes.Equal(got.Body.Bytes(), want.content) || h.Get("Content-Type") != want.contentType ||
			h.Get("Content-Disposition") != want.disposition || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Security-Policy") == "" {
			t.Errorf("download %s: %d %v", name, got.Code, h)
		}
	}

	// Bob reads the channel but not ada's free uploads, until she posts them.
	c.as = bob
	if rec := c.do(http.MethodGet, "/attachments/"+ids[0]+"/content", nil); rec.Code != http.StatusNotFound {
		t.Errorf("someone else's free upload: %d", rec.Code)
	}
	c.as = ada
	rec := c.do(http.MethodPost, "/channels/"+id+"/messages", map[string]any{"markdown": "", "attachmentIds": ids[:2]})
	if m := decode[api.Message](t, rec); rec.Code != http.StatusCreated || len(m.Attachments) != 2 || *m.Attachments[0].MessageId != m.Id {
		t.Fatalf("post with files: %d %s", rec.Code, rec.Body)
	}
	c.as = bob
	if rec := c.do(http.MethodGet, "/attachments/"+ids[0]+"/content", nil); rec.Code != http.StatusOK {
		t.Errorf("an attached file: %d", rec.Code)
	}
	if rec := c.do(http.MethodDelete, "/attachments/"+ids[2], nil); rec.Code != http.StatusNotFound {
		t.Errorf("bob deletes ada's upload: %d", rec.Code)
	}
	c.as = ada
	if rec := c.do(http.MethodDelete, "/attachments/"+ids[2], nil); rec.Code != http.StatusNoContent {
		t.Errorf("ada deletes her upload: %d", rec.Code)
	}
	if rec := c.do(http.MethodGet, "/attachments/"+ids[2]+"/content", nil); rec.Code != http.StatusNotFound {
		t.Errorf("a deleted upload: %d", rec.Code)
	}
}

// A file's record reads as its download does: the uploader's alone until
// a message holds it.
func TestAFilesRecordOverHTTP(t *testing.T) {
	ada, bob := uuid.NewV7(), uuid.NewV7()
	c := newClient(t, chattest.Accounts{ada: true, bob: true})
	c.as = ada
	channel := decode[api.Channel](t, c.do(http.MethodPost, "/channels", map[string]string{"name": "general", "kind": "public"}))
	a := decode[api.Attachment](t, c.upload(channel.Id.String(), "notes.txt", []byte("hello")))
	rec := c.do(http.MethodGet, "/attachments/"+a.Id.String(), nil)
	if got := decode[api.Attachment](t, rec); rec.Code != http.StatusOK || got.Id != a.Id || got.State != api.AttachmentStateReady || got.Scan != nil {
		t.Errorf("the uploader reads it: %d %s", rec.Code, rec.Body)
	}
	c.as = bob
	if rec := c.do(http.MethodGet, "/attachments/"+a.Id.String(), nil); rec.Code != http.StatusNotFound {
		t.Errorf("someone else's free upload: %d", rec.Code)
	}
}
