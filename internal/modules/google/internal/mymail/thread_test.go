// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mymail_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/mymail"
)

func (g *gmail) MailThread(_ context.Context, access, user, id string) ([]google.Mail, error) {
	g.asked = append(g.asked, access+" "+user)
	var out []google.Mail
	for _, m := range g.mails {
		if m.ThreadID == id && g.owners[access] == user {
			out = append(out, m)
		}
	}
	if len(out) == 0 {
		return nil, google.ErrNotFound
	}
	return out, nil
}

func (g *gmail) MailAttachment(_ context.Context, access, user, mailID, id string) ([]byte, error) {
	if g.owners[access] != user || mailID != "m2" || id != fmt.Sprint("fetch-", g.reads) {
		return nil, google.ErrNotFound
	}
	return []byte("Seats: 40"), nil
}

// A person's thread is read whole, its texts within one budget, and a
// file of a mail as text, by the person's assistant too, though Gmail
// names the file's content anew in each answer.
func TestAThreadAndAFileAreReadForThePerson(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.google.mails["m2"] = google.Mail{ID: "m2", ThreadID: "t1", Subject: "Re: Offer", Text: "Attached.",
		Attachments: []google.MailAttachment{
			{ID: "part-1", Name: "seats.txt", Type: "text/plain", Size: 9}, {ID: "img", Name: "logo.png", Type: "image/png", Size: 3},
		}}
	w.connect(t, "ada@example.org", google.AccessPersonalMail)
	mails, err := w.s.ThreadOf(t.Context(), w.ada, "", "t1")
	total := 0
	for _, m := range mails {
		total += len([]rune(m.Text))
	}
	if err != nil || len(mails) != 2 || total > mymail.MaxText {
		t.Fatalf("thread %d mails, %d characters, %v", len(mails), total, err)
	}
	a, err := w.s.AttachmentOf(t.Context(), w.ada, "", "m2", "part-1")
	if err != nil || a.Text != "Seats: 40" || a.Name != "seats.txt" {
		t.Fatalf("attachment %+v %v", a, err)
	}
	if _, err := w.s.AttachmentOf(t.Context(), w.ada, "", "m2", "img"); !errors.Is(err, google.ErrInvalidInput) {
		t.Errorf("an image: %v", err)
	}
	if _, err := w.s.AttachmentOf(t.Context(), w.ada, "", "m2", "../x"); !errors.Is(err, google.ErrInvalidInput) {
		t.Errorf("a bad id: %v", err)
	}
	if _, err := w.s.ThreadOf(t.Context(), w.guest, "", "t1"); !errors.Is(err, mymail.ErrNoMail) {
		t.Errorf("guest thread: %v", err)
	}
	tools := mymail.NewTools(w.s)
	got, err := tools.Call(t.Context(), module.AssistantToolContext{PersonID: w.ada}, mymail.ThreadTool, []byte(`{"threadId":"t1"}`))
	if err != nil || len(got.Read) != 2 || !strings.Contains(got.Text, `"attachments":[{"id":"part-1"`) {
		t.Fatalf("thread tool %q %+v %v", got.Text, got.Read, err)
	}
	got, err = tools.Call(t.Context(), module.AssistantToolContext{PersonID: w.ada}, mymail.AttachmentTool, []byte(`{"mailId":"m2","attachmentId":"part-1"}`))
	if err != nil || !strings.Contains(got.Text, "Seats: 40") {
		t.Errorf("a mail's file %q %v", got.Text, err)
	}
}
