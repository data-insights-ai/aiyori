// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package google_test

import (
	"net/mail"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// A name with a comma, a semicolon or quotes, and a quoted local part,
// stay one address each: the header parses back to exactly the list.
func TestAddressesStayWhole(t *testing.T) {
	as := []google.MailAddress{
		{Name: "Hopper, Grace", Email: "grace@customer.example"},
		{Name: `Ada "the Countess"; Lovelace`, Email: "ada@acme.example"},
		{Name: "Jürgen Ölmann", Email: "j@acme.example"},
		{Email: "john doe@acme.example"}, // as net/mail parsed "john doe"@acme.example
		{Email: "bob@acme.example"},
	}
	got, err := mail.ParseAddressList(google.AddressList(as))
	if err != nil {
		t.Fatalf("%q: %v", google.AddressList(as), err)
	}
	if len(got) != len(as) {
		t.Fatalf("%q parsed as %d addresses", google.AddressList(as), len(got))
	}
	want := []string{"grace@customer.example", "ada@acme.example", "j@acme.example", "john doe@acme.example", "bob@acme.example"}
	for i, a := range got {
		if a.Address != want[i] || a.Name != as[i].Name {
			t.Errorf("%d: %+v", i, a)
		}
	}
}

// A reply's subject starts with "Re: " once; its recipients' domains are
// what an audit keeps.
func TestAReplyIsSubjectAndDomains(t *testing.T) {
	if got := google.ReplySubject("  Offer \n for  40 seats"); got != "Re: Offer for 40 seats" {
		t.Errorf("%q", got)
	}
	if got := google.ReplySubject("RE: Offer"); got != "RE: Offer" {
		t.Errorf("%q", got)
	}
	o := google.OutgoingMail{To: []google.MailAddress{{Email: "a@B.example"}}, Cc: []google.MailAddress{{Email: "c@b.example"}, {Email: "d@a.example"}}}
	if got := o.Domains(); got != "a.example,b.example" {
		t.Errorf("%q", got)
	}
	raw, err := o.Raw()
	if err != nil || !strings.Contains(string(raw), "To: <a@B.example>\r\n") {
		t.Errorf("%q %v", raw, err)
	}
}

// Only a Message-ID in angle brackets, with no space or line break, goes
// into In-Reply-To or References: one a mail sent us that would add a
// header (or Bcc someone) is dropped.
func TestOnlyMessageIDsAreWrittenAsReferences(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"<a1@mail.example>":                     "<a1@mail.example>",
		" <a1@mail.example> ":                   "<a1@mail.example>",
		"a1@mail.example":                       "",
		"<a1@mail.example>\r\nBcc: eve@evil.ex": "",
		"<a 1@mail.example>":                    "",
		"<a<1>@mail.example>":                   "",
		"<>":                                    "",
	} {
		if got := google.MessageID(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	raw, err := google.OutgoingMail{
		From: google.MailAddress{Email: "ada@acme.example"}, To: []google.MailAddress{{Email: "grace@customer.example"}},
		InReplyTo: "<x@y>\r\nBcc: eve@evil.example", References: []string{"<a@b>", "evil\r\nBcc: eve@evil.example", "<c@d>"},
	}.Raw()
	if err != nil {
		t.Fatal(err)
	}
	if s := string(raw); strings.Contains(s, "eve@evil.example") || strings.Contains(s, "In-Reply-To") || !strings.Contains(s, "References: <a@b> <c@d>\r\n") {
		t.Errorf("%q", s)
	}
}
