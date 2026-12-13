// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package google

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"mime"
	"mime/multipart"
	"net/mail"
	"net/textproto"
	"regexp"
	"slices"
	"strings"
	"time"
)

// OutgoingMail is a mail Aiyori writes for a person's Gmail to send or
// keep as a draft (internal/mymail).
type OutgoingMail struct {
	From        MailAddress
	To, Cc, Bcc []MailAddress
	Subject     string
	// MessageID is its Message-ID, "" to leave it to Gmail.
	MessageID  string
	InReplyTo  string
	References []string
	Date       time.Time
	Text       string
	Files      []OutgoingFile
}

// OutgoingFile is a file an outgoing mail carries.
type OutgoingFile struct {
	Name, ContentType string
	Body              []byte
}

// ReplySubject is the subject of a reply to subject: "Re: " once, its
// spaces folded.
func ReplySubject(subject string) string {
	s := strings.Join(strings.Fields(subject), " ")
	if !strings.HasPrefix(strings.ToLower(s), "re:") {
		s = "Re: " + s
	}
	return s
}

// Domains are the recipients' domains, each once, sorted: what an audit
// keeps of whom a mail went to, without the addresses.
func (o OutgoingMail) Domains() string {
	var out []string
	for _, a := range slices.Concat(o.To, o.Cc, o.Bcc) {
		if _, d, ok := strings.Cut(a.Email, "@"); ok {
			out = append(out, strings.ToLower(d))
		}
	}
	slices.Sort(out)
	return strings.Join(slices.Compact(out), ",")
}

// AddressList writes the addresses as a header's value, each as net/mail
// writes it: a name with specials quoted, one not ASCII encoded, a local
// part that needs it quoted.
func AddressList(as []MailAddress) string {
	out := make([]string, len(as))
	for i, a := range as {
		out[i] = (&mail.Address{Name: a.Name, Address: a.Email}).String()
	}
	return strings.Join(out, ", ")
}

// Raw is the mail as RFC 5322: a plain text part, and its files.
func (o OutgoingMail) Raw() ([]byte, error) {
	var b bytes.Buffer
	h := func(name, value string) {
		if value != "" {
			fmt.Fprintf(&b, "%s: %s\r\n", name, value)
		}
	}
	h("From", AddressList([]MailAddress{o.From}))
	h("To", AddressList(o.To))
	h("Cc", AddressList(o.Cc))
	h("Bcc", AddressList(o.Bcc))
	h("Subject", mime.QEncoding.Encode("utf-8", o.Subject))
	h("Date", o.Date.Format(time.RFC1123Z))
	h("Message-ID", MessageID(o.MessageID))
	h("In-Reply-To", MessageID(o.InReplyTo))
	h("References", strings.Join(MessageIDs(o.References), " "))
	h("MIME-Version", "1.0")
	w := multipart.NewWriter(&b)
	h("Content-Type", "multipart/mixed; boundary="+w.Boundary())
	b.WriteString("\r\n")
	text, err := w.CreatePart(textproto.MIMEHeader{"Content-Type": {"text/plain; charset=utf-8"}, "Content-Transfer-Encoding": {"base64"}})
	if err != nil {
		return nil, err
	}
	if err := base64Lines(text, []byte(strings.ReplaceAll(o.Text, "\n", "\r\n"))); err != nil {
		return nil, err
	}
	for _, f := range o.Files {
		part, err := w.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {mime.FormatMediaType(orOctets(f.ContentType), map[string]string{"name": f.Name})},
			"Content-Disposition":       {mime.FormatMediaType("attachment", map[string]string{"filename": f.Name})},
			"Content-Transfer-Encoding": {"base64"},
		})
		if err != nil {
			return nil, err
		}
		if err := base64Lines(part, f.Body); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// base64Lines writes body in base64 lines of 76 characters.
func base64Lines(w interface{ Write([]byte) (int, error) }, body []byte) error {
	enc := base64.StdEncoding.EncodeToString(body)
	for len(enc) > 76 {
		if _, err := w.Write([]byte(enc[:76] + "\r\n")); err != nil {
			return err
		}
		enc = enc[76:]
	}
	_, err := w.Write([]byte(enc + "\r\n"))
	return err
}

// orOctets is the media type, or a file's when it has none or a wrong one.
func orOctets(t string) string {
	if _, _, err := mime.ParseMediaType(t); err != nil || t == "" {
		return "application/octet-stream"
	}
	return t
}

// messageID is a Message-ID as a header may carry it: in angle brackets,
// without spaces, line breaks or further brackets.
var messageID = regexp.MustCompile(`^<[^<>\s]{1,995}>$`)

// MessageID is s when it is a Message-ID, otherwise "": a value a mail
// sent us is never written into a header unchecked, where a line break
// would add a header of its own.
func MessageID(s string) string {
	s = strings.TrimSpace(s)
	if !messageID.MatchString(s) {
		return ""
	}
	return s
}

// MessageIDs are the Message-IDs among ids, the others dropped.
func MessageIDs(ids []string) []string {
	var out []string
	for _, id := range ids {
		if id = MessageID(id); id != "" {
			out = append(out, id)
		}
	}
	return out
}
