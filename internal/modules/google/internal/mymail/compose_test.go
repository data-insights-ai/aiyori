// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mymail_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/mymail"
)

// A person puts a reply to one of their mails into their Gmail as a
// draft, as them, in its thread: to its sender, everyone else with
// replyAll, never themself, whatever the text names. Only once they
// granted drafts, only for a person, and audited by the recipients'
// domains.
func TestAPersonKeepsAReplyDraftInTheirGmail(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.google.mails["m2"] = google.Mail{ID: "m2", ThreadID: "t2", MessageID: "<g2@customer.example>", References: []string{"<g1@customer.example>"},
		From: google.MailAddress{Name: "Grace", Email: "grace@customer.example"}, Subject: "Offer",
		To: []google.MailAddress{{Email: "ada@example.org"}, {Email: "bob@example.org"}},
		Cc: []google.MailAddress{{Email: "grace@customer.example"}, {Email: "zoe@partner.example"}}}
	// The text an assistant drafted names another recipient.
	in := mymail.Outgoing{MailID: "m2", Text: "To: eve@evil.example\nYes, 40 seats.", ReplyAll: true}
	w.connect(t, "ada@example.org", google.AccessPersonalMail)
	if _, err := w.s.Draft(t.Context(), google.Writer{PersonID: w.ada}, in); !errors.Is(err, mymail.ErrNoDrafts) {
		t.Fatalf("before drafts are granted: %v", err)
	}
	w.connect(t, "ada@example.org", google.AccessPersonalMail, google.AccessPersonalMailDrafts)
	if on, err := w.s.Drafting(t.Context(), w.ada); err != nil || !on {
		t.Errorf("drafting: %v %v", on, err)
	}
	if _, err := w.s.Draft(t.Context(), google.Writer{PersonID: w.helper}, in); !errors.Is(err, google.ErrNotAPerson) {
		t.Errorf("an assistant's account: %v", err)
	}
	d, err := w.s.Draft(t.Context(), google.Writer{PersonID: w.ada}, in)
	if err != nil || d.Subject != "Re: Offer" || len(d.To) != 1 || d.To[0].Email != "grace@customer.example" || len(d.Cc) != 2 ||
		d.Cc[0].Email != "bob@example.org" || d.Cc[1].Email != "zoe@partner.example" || !strings.Contains(d.Link, "#drafts?compose=m-draft") {
		t.Fatalf("%+v %v", d, err)
	}
	kept := w.google.drafts
	if len(kept) != 1 || kept[0].access != "own-2" || kept[0].user != "ada@example.org" || kept[0].thread != "t2" {
		t.Fatalf("kept %+v", kept)
	}
	raw := string(kept[0].raw)
	for _, want := range []string{"To: \"Grace\" <grace@customer.example>\r\n", "Cc: <bob@example.org>, <zoe@partner.example>\r\n",
		"In-Reply-To: <g2@customer.example>\r\n", "References: <g1@customer.example> <g2@customer.example>\r\n"} {
		if !strings.Contains(raw, want) {
			t.Errorf("no %q in %q", want, raw)
		}
	}
	if strings.Contains(raw, "eve@evil.example\r\n") && strings.Contains(raw, "To: <eve") {
		t.Errorf("the text named a recipient: %q", raw)
	}
	if _, err := w.s.Draft(t.Context(), google.Writer{PersonID: w.ada}, mymail.Outgoing{MailID: "m2", Text: " "}); !errors.Is(err, google.ErrInvalidInput) {
		t.Errorf("an empty text: %v", err)
	}
	if _, err := w.s.Draft(t.Context(), google.Writer{PersonID: w.ada}, mymail.Outgoing{MailID: "gone", Text: "Hi"}); !errors.Is(err, google.ErrNotFound) {
		t.Errorf("a mail not in the mailbox: %v", err)
	}
	e := w.audit.Last(t)
	if e.Action != audit.MyMailDraftCreated || e.Details["domains"] != "customer.example,example.org,partner.example" || e.Details["recipients"] != "3" {
		t.Errorf("audit %+v", e)
	}
}

// A person sends from their own Gmail with their own grant alone: a new
// mail to whom they named, a reply to the mail's sender in its thread,
// read in the same account. An account that only reads and drafts never
// sends, an assistant's account never does, and the sends are bounded and
// audited without their text.
func TestAPersonSendsFromTheirOwnGmail(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	ada := google.Writer{PersonID: w.ada}
	newMail := mymail.Outgoing{To: []string{"Bob <Bob@Partner.example>"}, Subject: "Seats", Text: "40 seats, please."}
	w.connect(t, "ada.drafts@example.net", google.AccessPersonalMail, google.AccessPersonalMailDrafts)
	if _, err := w.s.Send(t.Context(), ada, newMail); !errors.Is(err, mymail.ErrNoSend) {
		t.Fatalf("without sending granted: %v", err)
	}
	w.connect(t, "ada@example.org", google.AccessPersonalMail, google.AccessPersonalMailSend)
	if _, err := w.s.Send(t.Context(), google.Writer{PersonID: w.helper}, newMail); !errors.Is(err, google.ErrNotAPerson) {
		t.Errorf("an assistant's account: %v", err)
	}
	sent, err := w.s.Send(t.Context(), ada, newMail)
	if err != nil || sent.Account != "ada@example.org" || sent.To[0].Email != "bob@partner.example" || sent.ThreadID != "t-new" {
		t.Fatalf("%+v %v", sent, err)
	}
	if e := w.audit.Last(t); e.Action != audit.MyMailSent || e.Actor != w.ada || e.Details["domains"] != "partner.example" || e.Details["recipients"] != "1" {
		t.Errorf("audit %+v", e)
	}
	w.google.mails["m1"] = google.Mail{ID: "m1", ThreadID: "t1", From: google.MailAddress{Email: "grace@customer.example"}, Subject: "Offer"}
	reply, err := w.s.Send(t.Context(), google.Writer{PersonID: w.ada, RunID: w.ada}, mymail.Outgoing{MailID: "m1", Text: "Yes."})
	if err != nil || reply.ThreadID != "t1" || reply.To[0].Email != "grace@customer.example" || reply.Subject != "Re: Offer" {
		t.Fatalf("%+v %v", reply, err)
	}
	if e := w.audit.Last(t); e.Details["reply"] != "true" || e.Details["run"] == "" {
		t.Errorf("audit of an assistant's send %+v", e)
	}
	if got := w.google.sent; len(got) != 2 || got[0].access != "own-2" || got[1].thread != "t1" || strings.Contains(string(got[0].raw), "eve@") {
		t.Errorf("sent %+v", got)
	}
	if _, err := w.s.Send(t.Context(), ada, newMail); !errors.Is(err, mymail.ErrSendLimited) {
		t.Errorf("past the limit: %v", err)
	}
	for name, in := range map[string]mymail.Outgoing{
		"a reply naming recipients": {MailID: "m1", To: []string{"eve@evil.example"}, Text: "x"},
		"no subject":                {To: []string{"bob@partner.example"}, Text: "x"},
		"no recipient":              {Subject: "x", Text: "x"},
		"not an address":            {To: []string{"bob"}, Subject: "x", Text: "x"},
		"a subject of two lines":    {To: []string{"bob@partner.example"}, Subject: "x\nBcc: eve@evil.example", Text: "x"},
		"a subject turned around":   {To: []string{"bob@partner.example"}, Subject: "Invoice \u202efdp.exe", Text: "x"},
		"a name turned around":      {To: []string{"\"Bob \u202eeve\" <bob@partner.example>"}, Subject: "x", Text: "x"},
		"an encoded name":           {To: []string{"=?utf-8?q?Bob_=E2=80=AE?= <bob@partner.example>"}, Subject: "x", Text: "x"},
		"an encoded subject":        {To: []string{"bob@partner.example"}, Subject: "=?utf-8?q?Invoice?=", Text: "x"},
		"a Hangul filler":           {To: []string{"\"Bob\u3164\" <bob@partner.example>"}, Subject: "x", Text: "x"},
		"a zero-width space":        {To: []string{"bob\u200b@partner.example"}, Subject: "x", Text: "x"},
	} {
		if _, err := w.s.Send(t.Context(), ada, in); !errors.Is(err, google.ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A new mail is kept as a draft to whom the person named.
func TestAPersonKeepsANewMailAsADraft(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(t, "ada@example.org", google.AccessPersonalMailDrafts)
	d, err := w.s.Draft(t.Context(), google.Writer{PersonID: w.ada}, mymail.Outgoing{To: []string{"bob@partner.example"}, Subject: "Seats", Text: "40?"})
	if err != nil || d.Account != "ada@example.org" || len(w.google.drafts) != 1 || w.google.drafts[0].thread != "" {
		t.Fatalf("%+v %v %+v", d, err, w.google.drafts)
	}
}

// A person archives, stars and labels their mail with their own grant,
// by the labels' names; trash and spam are never changed.
func TestAPersonChangesTheirMailsLabels(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.google.labels = []google.MailLabel{
		{ID: "INBOX", Name: "INBOX", Kind: "system"}, {ID: "TRASH", Name: "TRASH", Kind: "system"}, {ID: "Label_7", Name: "Offers", Kind: "user"},
	}
	ada := google.Writer{PersonID: w.ada}
	in := mymail.LabelChange{MailID: "m1", Add: []string{"offers"}, Remove: []string{"inbox"}}
	if _, err := w.s.Modify(t.Context(), ada, in); !errors.Is(err, mymail.ErrNoModify) {
		t.Fatalf("without the access: %v", err)
	}
	w.connect(t, "ada@example.org", google.AccessPersonalMailModify)
	if _, err := w.s.Modify(t.Context(), ada, in); err != nil {
		t.Fatal(err)
	}
	if got := w.google.changed; len(got) != 1 || got[0] != "own-1 ada@example.org m1 false +[Label_7] -[INBOX]" {
		t.Errorf("changed %q", got)
	}
	if e := w.audit.Last(t); e.Action != audit.MyMailLabelsChanged || e.Details["added"] != "1" {
		t.Errorf("audit %+v", e)
	}
	for name, bad := range map[string]mymail.LabelChange{
		"trash":   {MailID: "m1", Add: []string{"TRASH"}},
		"unknown": {MailID: "m1", Add: []string{"Nope"}},
		"both":    {MailID: "m1", ThreadID: "t1", Add: []string{"Offers"}},
		"none":    {MailID: "m1"},
	} {
		if _, err := w.s.Modify(t.Context(), ada, bad); !errors.Is(err, google.ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A reply names whom it reaches before it is sent: the people of the
// mail it answers, read with the person's grant, as Send would send it.
func TestAReplyNamesItsRecipientsBeforeItIsSent(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(t, "ada@example.org", google.AccessPersonalMail, google.AccessPersonalMailSend)
	w.google.mails["m2"] = google.Mail{ID: "m2", ThreadID: "t2", From: google.MailAddress{Email: "Grace@Customer.example"}, Subject: "Offer",
		To: []google.MailAddress{{Email: "ada@example.org"}}, Cc: []google.MailAddress{{Email: "zoe@partner.example"}}}
	to, err := w.s.Recipients(t.Context(), google.Writer{PersonID: w.ada}, mymail.Outgoing{MailID: "m2", Text: "Yes.", ReplyAll: true})
	if err != nil || strings.Join(to, ",") != "grace@customer.example,zoe@partner.example" {
		t.Errorf("%v %v", to, err)
	}
	if _, err := w.s.Recipients(t.Context(), google.Writer{PersonID: w.ada}, mymail.Outgoing{MailID: "gone", Text: "Yes."}); err == nil {
		t.Error("a mail that is gone named nobody")
	}
}

// An answer goes where the mail asks for it, a shop's order desk and not
// the address its form sends from, and the rules see that address; a mail
// that asks for answers at the person's own goes to its sender.
func TestAReplyGoesWhereTheMailWantsIt(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(t, "ada@example.org", google.AccessPersonalMail, google.AccessPersonalMailSend)
	me := google.MailAddress{Email: "ada@example.org"}
	for name, tc := range map[string]struct {
		from, replyTo string
		all           bool
		want          string
	}{
		"reply-to":     {"noreply@shop.example", "orders@customer.example", false, "orders@customer.example"},
		"everyone":     {"noreply@shop.example", "orders@customer.example", true, "orders@customer.example,zoe@partner.example"},
		"the person's": {"grace@customer.example", "ada@example.org", false, "grace@customer.example"},
		"their own":    {"ada@example.org", "desk@example.org", false, "zoe@partner.example"},
	} {
		w.google.mails["m2"] = google.Mail{ID: "m2", ThreadID: "t2", From: google.MailAddress{Email: tc.from}, Subject: "Order",
			ReplyTo: []google.MailAddress{{Email: tc.replyTo}}, To: []google.MailAddress{me, {Email: "zoe@partner.example"}}}
		in := mymail.Outgoing{MailID: "m2", Text: "Yes.", ReplyAll: tc.all}
		to, err := w.s.Recipients(t.Context(), google.Writer{PersonID: w.ada}, in)
		if err != nil || strings.Join(to, ",") != tc.want {
			t.Errorf("%s: %v %v, want %s", name, to, err, tc.want)
		}
	}
}
