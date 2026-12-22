// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package googleapi

import (
	"cmp"
	"encoding/base64"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/data-insights-ai/aiyori/internal/module/htmltext"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// gmailPart is a part of a Gmail message as format=full gives it.
type gmailPart struct {
	PartID   string `json:"partId"`
	MimeType string `json:"mimeType"`
	Filename string `json:"filename"`
	Headers  []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"headers"`
	Body struct {
		AttachmentID string `json:"attachmentId"`
		Size         int64  `json:"size"`
		Data         string `json:"data"`
	} `json:"body"`
	Parts []gmailPart `json:"parts"`
}

// gmailMessage is a Gmail message.
type gmailMessage struct {
	ID       string    `json:"id"`
	ThreadID string    `json:"threadId"`
	LabelIDs []string  `json:"labelIds"`
	Snippet  string    `json:"snippet"`
	Internal string    `json:"internalDate"`
	Payload  gmailPart `json:"payload"`
}

// header is the first value of the header name.
func (p gmailPart) header(name string) string {
	for _, h := range p.Headers {
		if strings.EqualFold(h.Name, name) {
			return h.Value
		}
	}
	return ""
}

// name is p's name in its mail: Gmail's partId, immutable, written as an
// attachment's id may be (1.2 is part-1-2); the mail itself has none.
func (p gmailPart) name() string {
	return "part-" + cmp.Or(strings.ReplaceAll(p.PartID, ".", "-"), "mail")
}

// mail is the message as google.Mail.
func (m gmailMessage) mail() google.Mail {
	p := m.Payload
	out := google.Mail{
		ID: m.ID, ThreadID: m.ThreadID, Snippet: html.UnescapeString(m.Snippet), Sent: slices.Contains(m.LabelIDs, "SENT"),
		MessageID: google.MessageID(p.header("Message-ID")), InReplyTo: google.MessageID(p.header("In-Reply-To")),
		References: google.MessageIDs(strings.Fields(p.header("References"))), Subject: decodeWords(p.header("Subject")),
		To: addresses(p.header("To")), Cc: addresses(p.header("Cc")), Bcc: addresses(p.header("Bcc")),
		ReplyTo: addresses(p.header("Reply-To")),
	}
	if from := addresses(p.header("From")); len(from) > 0 {
		out.From = from[0]
	}
	if ms, err := strconv.ParseInt(m.Internal, 10, 64); err == nil {
		out.Received = time.UnixMilli(ms).UTC()
	}
	out.Date = out.Received
	if d, err := mail.ParseDate(p.header("Date")); err == nil {
		out.Date = d.UTC()
	}
	out.Mail = isMail(m.LabelIDs)
	var plain, rich string
	walk(p, func(part gmailPart) {
		switch {
		case part.Filename != "" && part.Body.AttachmentID != "":
			out.Attachments = append(out.Attachments, google.MailAttachment{
				ID: part.name(), FetchID: part.Body.AttachmentID, Name: part.Filename, Type: part.MimeType, Size: part.Body.Size,
			})
		case part.MimeType == "text/plain" && plain == "":
			plain = text(part.Body.Data)
		case part.MimeType == "text/html" && rich == "":
			rich, _ = htmltext.Text(text(part.Body.Data))
		}
	})
	out.Text = plain
	if out.Text == "" {
		out.Text = rich
	}
	return out
}

// walk calls fn on p and each part within, in order.
func walk(p gmailPart, fn func(gmailPart)) {
	fn(p)
	for _, c := range p.Parts {
		walk(c, fn)
	}
}

// decodeWords decodes a header's encoded words (RFC 2047).
func decodeWords(s string) string {
	if d, err := new(mail.AddressParser).WordDecoder.DecodeHeader(s); err == nil {
		return d
	}
	return s
}

// addresses reads an address list; a malformed one gives what parses.
func addresses(s string) []google.MailAddress {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	list, err := mail.ParseAddressList(s)
	if err != nil {
		for f := range strings.SplitSeq(s, ",") {
			if a, err := mail.ParseAddress(strings.TrimSpace(f)); err == nil {
				list = append(list, a)
			}
		}
	}
	out := make([]google.MailAddress, 0, len(list))
	for _, a := range list {
		out = append(out, google.MailAddress{Name: a.Name, Email: strings.ToLower(a.Address)})
	}
	return out
}

// decode64 reads Gmail's base64, URL-safe, with or without padding.
func decode64(s string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
}

// text is a body's data as text; none when it does not decode.
func text(data string) string {
	b, err := decode64(data)
	if err != nil {
		return ""
	}
	return strings.ToValidUTF8(strings.ReplaceAll(string(b), "\r\n", "\n"), "")
}

// isMail says the labels are those of a mail that came or went: in the
// inbox or sent, and no draft, spam, trash or chat.
func isMail(labels []string) bool {
	for _, l := range labels {
		if l == "DRAFT" || l == "SPAM" || l == "TRASH" || l == "CHAT" {
			return false
		}
	}
	return slices.Contains(labels, "INBOX") || slices.Contains(labels, "SENT")
}
