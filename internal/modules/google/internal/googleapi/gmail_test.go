// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package googleapi_test

import (
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/googleapi"
)

func b64(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }

// A mail gives its parties, threading headers,
// its text (from HTML when it has no plain text) and attachments; a mail
// is sent in its thread.
func TestGmailReadsAndSendsAMailbox(t *testing.T) {
	t.Parallel()
	var sent map[string]string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /gmail/v1/users/{user}/messages/{id}", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, `{"id":"m1","threadId":"t1","labelIds":["INBOX"],"snippet":"Hi &amp; hello","payload":{"mimeType":"multipart/mixed",
			"headers":[{"name":"From","value":"Ada Customer <Ada@Acme.example>"},{"name":"To","value":"support@example.org, bob@example.org"},
			{"name":"Reply-To","value":"Orders <Orders@acme.example>"},
			{"name":"Cc","value":"=?UTF-8?Q?Z=C3=B6e?= <zoe@acme.example>"},{"name":"Subject","value":"=?UTF-8?Q?Gr=C3=BC=C3=9Fe?="},
			{"name":"Message-ID","value":"<a1@acme.example>"},{"name":"References","value":"<a0@acme.example>"},
			{"name":"Date","value":"Wed, 02 Dec 2026 09:00:00 +0100"}],
			"parts":[{"mimeType":"text/html","body":{"data":%q}},
			{"partId":"1.2","mimeType":"application/pdf","filename":"offer.pdf","body":{"attachmentId":"att1","size":3}}]}}`,
			b64("<html><head><style>p{}</style></head><body><p>Hello <b>team</b></p><p>Second</p></body></html>"))
	})
	mux.HandleFunc("GET /gmail/v1/users/{user}/messages/{id}/attachments/{att}", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, `{"data":%q}`, b64("pdf"))
	})
	mux.HandleFunc("POST /gmail/v1/users/{user}/messages/send", func(w http.ResponseWriter, r *http.Request) {
		_ = json.UnmarshalRead(r.Body, &sent)
		_, _ = fmt.Fprint(w, `{"id":"m3","threadId":"t1"}`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c := googleapi.New(srv.Client(), googleapi.WithBase(srv.URL))
	ctx := t.Context()

	m, err := c.Mail(ctx, "tok", "support@example.org", "m1")
	if err != nil || m.From != (google.MailAddress{Name: "Ada Customer", Email: "ada@acme.example"}) || len(m.To) != 2 ||
		!slices.Equal(m.ReplyTo, []google.MailAddress{{Name: "Orders", Email: "orders@acme.example"}}) ||
		m.Cc[0].Name != "Zöe" || m.Subject != "Grüße" || m.MessageID != "<a1@acme.example>" || m.Text != "Hello team\n\nSecond" ||
		m.Snippet != "Hi & hello" || len(m.Attachments) != 1 || m.Attachments[0].Name != "offer.pdf" ||
		m.Attachments[0].ID != "part-1-2" || m.Attachments[0].FetchID != "att1" || m.Date.Hour() != 8 || !m.Mail {
		t.Errorf("mail %+v %v", m, err)
	}
	if b, err := c.MailAttachment(ctx, "tok", "support@example.org", "m1", "att1"); err != nil || string(b) != "pdf" {
		t.Errorf("attachment %q %v", b, err)
	}
	id, thread, err := c.SendMail(ctx, "tok", "support@example.org", []byte("To: ada@acme.example\r\n\r\nHi"), "t1")
	if err != nil || id != "m3" || thread != "t1" || sent["threadId"] != "t1" || sent["raw"] != b64("To: ada@acme.example\r\n\r\nHi") {
		t.Errorf("sent %q %q %v %v", id, thread, sent, err)
	}
}

// A thread is read whole, each mail with its text; one not there is not
// found.
func TestGmailReadsAThread(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /gmail/v1/users/{user}/threads/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") != "t1" || r.URL.Query().Get("format") != "full" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = fmt.Fprintf(w, `{"messages":[{"id":"m1","threadId":"t1","payload":{"mimeType":"text/plain","body":{"data":%q}}},
			{"id":"m2","threadId":"t1","payload":{"mimeType":"text/plain","body":{"data":%q}}}]}`, b64("Offer?"), b64("Yes."))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c := googleapi.New(srv.Client(), googleapi.WithBase(srv.URL))
	ctx := t.Context()
	if th, err := c.MailThread(ctx, "tok", "ada@example.org", "t1"); err != nil || len(th) != 2 || th[0].Text != "Offer?" || th[1].ID != "m2" {
		t.Errorf("thread %+v %v", th, err)
	}
	if _, err := c.MailThread(ctx, "tok", "ada@example.org", "t9"); !errors.Is(err, google.ErrNotFound) {
		t.Errorf("no thread: %v", err)
	}
}

// A reply draft is kept in its thread, as the mailbox's user, and never
// sent.
func TestGmailKeepsADraft(t *testing.T) {
	t.Parallel()
	var kept struct {
		Message map[string]string `json:"message"`
	}
	user := ""
	mux := http.NewServeMux()
	mux.HandleFunc("POST /gmail/v1/users/{user}/drafts", func(w http.ResponseWriter, r *http.Request) {
		user = r.PathValue("user")
		_ = json.UnmarshalRead(r.Body, &kept)
		_, _ = fmt.Fprint(w, `{"id":"r-1","message":{"id":"m9","threadId":"t1"}}`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c := googleapi.New(srv.Client(), googleapi.WithBase(srv.URL))
	draft, mail, err := c.CreateDraft(t.Context(), "tok", "ada@example.org", []byte("To: grace@customer.example\r\n\r\nYes"), "t1")
	if err != nil || draft != "r-1" || mail != "m9" || user != "ada@example.org" || kept.Message["threadId"] != "t1" ||
		kept.Message["raw"] != b64("To: grace@customer.example\r\n\r\nYes") {
		t.Errorf("%q %q %q %+v %v", draft, mail, user, kept, err)
	}
}
