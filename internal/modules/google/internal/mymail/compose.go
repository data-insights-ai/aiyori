// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mymail

import (
	"context"
	"fmt"
	"net/mail"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/connections"
)

// MaxDraft bounds a mail's text, in characters.
const MaxDraft = 20_000

// maxRecipients bounds a mail's recipients: Gmail's own limit is far
// above.
const maxRecipients = 50

// maxSubject bounds a new mail's subject, RFC 5322's line.
const maxSubject = 998

// ErrNoDrafts: none of the person's accounts lets Aiyori put drafts
// into their Gmail.
var ErrNoDrafts = fmt.Errorf("%w: connect your Google account with drafts under Settings → Connectors first", google.ErrConflict)

// ErrNoSend: none of the person's accounts lets Aiyori send their mail.
var ErrNoSend = fmt.Errorf("%w: connect your Google account with sending mail under Settings → Connectors first", google.ErrConflict)

// ErrDraftsLimited: the person put too many drafts into Gmail for now.
var ErrDraftsLimited = fmt.Errorf("%w: too many drafts for now; try again later", identity.ErrRateLimited)

// ErrSendLimited: the person sent too many mails through Aiyori for now.
var ErrSendLimited = fmt.Errorf("%w: too many mails sent for now; try again later", identity.ErrRateLimited)

// Outgoing is a mail a person drafts or sends: a reply to one of their
// mails (MailID, its recipients from that mail, never from the text), or
// a new mail to the recipients they named. Account is the mailbox, their
// first that grants it when empty.
type Outgoing struct {
	Account  string
	MailID   string
	ReplyAll bool
	To, Cc   []string
	Subject  string
	Text     string
}

// Composed is a draft kept in the person's Gmail, which they open there
// (Link), or a mail sent from it.
type Composed struct {
	ID       string
	ThreadID string
	To, Cc   []google.MailAddress
	Subject  string
	Link     string
	Account  string
}

// check normalizes in and refuses what is not one whole mail.
func (in *Outgoing) check() error {
	in.Text = strings.TrimSpace(in.Text)
	if in.Text == "" || utf8.RuneCountInString(in.Text) > MaxDraft {
		return google.Invalid("text", "1 to "+strconv.Itoa(MaxDraft)+" characters")
	}
	if in.MailID != "" {
		in.MailID = google.MailIDOf(in.MailID)
		if len(in.To)+len(in.Cc) > 0 || in.Subject != "" {
			return google.Invalid("to, cc and subject", "absent for a reply, whose recipients and subject are the mail's")
		}
		return checkID("mailId", in.MailID)
	}
	in.Subject = strings.TrimSpace(in.Subject)
	if !oneLineSubject(in.Subject) {
		return google.Invalid("subject", fmt.Sprintf("1 to %d characters on one line for a new mail, without invisible or direction characters", maxSubject))
	}
	if len(in.To) == 0 || len(in.To)+len(in.Cc) > maxRecipients {
		return google.Invalid("to", fmt.Sprintf("1 to %d recipients for a new mail", maxRecipients))
	}
	return nil
}

// addresses are list as mail addresses, normalized.
func addresses(field string, list []string) ([]google.MailAddress, error) {
	out := make([]google.MailAddress, len(list))
	for i, a := range list {
		addr, err := mail.ParseAddress(a)
		// The parsed name and address too: ParseAddress decodes what the
		// raw text hides.
		if err != nil || module.Disguised(a) || module.Disguised(addr.Name) || module.Disguised(addr.Address) {
			return nil, google.Invalid(field, "email addresses, without invisible or direction characters")
		}
		out[i] = google.MailAddress{Name: addr.Name, Email: connectors.AccountAddress(addr.Address)}
	}
	return out, nil
}

// newMail is a new mail from address to the recipients in names.
func newMail(in Outgoing, address string, now time.Time) (google.OutgoingMail, error) {
	to, err := addresses("to", in.To)
	if err != nil {
		return google.OutgoingMail{}, err
	}
	cc, err := addresses("cc", in.Cc)
	if err != nil {
		return google.OutgoingMail{}, err
	}
	return google.OutgoingMail{From: google.MailAddress{Email: address}, To: to, Cc: cc, Subject: in.Subject, Date: now, Text: in.Text}, nil
}

// Draft puts the writer's mail into their Gmail as a draft; they send it
// there. A reply is written in the account the mail is read in, never one account's
// mail answered in another's mailbox. Audited with the recipients' domains,
// never the text; bounded per person (Drafts).
func (s *Service) Draft(ctx context.Context, w google.Writer, in Outgoing) (Composed, error) {
	if err := s.CheckPerson(ctx, w); err != nil {
		return Composed{}, err
	}
	if err := in.check(); err != nil {
		return Composed{}, err
	}
	if in.MailID == "" {
		return s.draftNew(ctx, w, in)
	}
	drafting, err := s.Drafting(ctx, w.PersonID)
	if err != nil {
		return Composed{}, err
	}
	if !drafting {
		return Composed{}, ErrNoDrafts
	}
	var out Composed
	err = s.withReach(ctx, w.PersonID, in.Account, func(g google.Gmail, read connections.Reach, address string) error {
		m, err := g.Mail(ctx, read.Access, address, in.MailID)
		if err != nil {
			return err
		}
		o, err := replyTo(m, address, in, s.Now())
		if err != nil {
			return err
		}
		r, ok, err := s.conns.ReachLike(ctx, read, w.PersonID, google.AccessPersonalMailDrafts)
		if err != nil {
			return err
		}
		if !ok {
			return ErrNoDrafts
		}
		out, err = s.keep(ctx, w, r, o, address, m.ThreadID)
		return err
	})
	return out, err
}

// draftNew keeps a new mail as a draft, with the grant for drafts.
func (s *Service) draftNew(ctx context.Context, w google.Writer, in Outgoing) (Composed, error) {
	g := s.Gmail
	if g == nil {
		return Composed{}, ErrNoDrafts
	}
	r, ok, err := s.conns.ReachFor(ctx, w.PersonID, google.AccessPersonalMailDrafts, in.Account)
	if err != nil {
		return Composed{}, err
	}
	if !ok {
		return Composed{}, ErrNoDrafts
	}
	address := r.Account
	o, err := newMail(in, address, s.Now())
	if err != nil {
		return Composed{}, err
	}
	return s.keep(ctx, w, r, o, address, "")
}

// keep writes the draft with r, acting as the person in their mailbox,
// and records it.
func (s *Service) keep(ctx context.Context, w google.Writer, r connections.Reach, o google.OutgoingMail, address, threadID string) (Composed, error) {
	if err := allow(ctx, s.Drafts, w, ErrDraftsLimited); err != nil {
		return Composed{}, err
	}
	raw, err := o.Raw()
	if err != nil {
		return Composed{}, err
	}
	id, mailID, err := s.Gmail.CreateDraft(ctx, r.Access, address, raw, threadID)
	if err != nil {
		return Composed{}, refused(err)
	}
	s.RecordWrite(ctx, w, audit.MyMailDraftCreated, "users/"+w.PersonID.String(), address, map[string]string{
		"reply": strconv.FormatBool(threadID != ""), "recipients": strconv.Itoa(len(o.To) + len(o.Cc)), "domains": o.Domains(),
	})
	return Composed{ID: id, ThreadID: threadID, To: o.To, Cc: o.Cc, Subject: o.Subject, Link: draftLink(address, mailID), Account: address}, nil
}

// Send sends the writer's mail from their own Gmail, with their own grant
// alone: a reply reads the mail it answers in the same account. Audited
// with the recipients' count and domains, never the text; bounded per
// person (Senders).
func (s *Service) Send(ctx context.Context, w google.Writer, in Outgoing) (Composed, error) {
	if err := s.CheckPerson(ctx, w); err != nil {
		return Composed{}, err
	}
	if err := in.check(); err != nil {
		return Composed{}, err
	}
	g := s.Gmail
	if g == nil {
		return Composed{}, ErrNoSend
	}
	send, ok, err := s.conns.ReachFor(ctx, w.PersonID, google.AccessPersonalMailSend, in.Account)
	if err != nil {
		return Composed{}, err
	}
	if !ok {
		return Composed{}, ErrNoSend
	}
	address := send.Account
	o, thread, err := s.outgoing(ctx, w, in, address)
	if err != nil {
		return Composed{}, err
	}
	if err := allow(ctx, s.Senders, w, ErrSendLimited); err != nil {
		return Composed{}, err
	}
	raw, err := o.Raw()
	if err != nil {
		return Composed{}, err
	}
	id, thread, err := g.SendMail(ctx, send.Access, address, raw, thread)
	if err != nil {
		return Composed{}, refused(err)
	}
	s.RecordWrite(ctx, w, audit.MyMailSent, "users/"+w.PersonID.String(), address, map[string]string{
		"mailId": id, "reply": strconv.FormatBool(in.MailID != ""), "recipients": strconv.Itoa(len(o.To) + len(o.Cc)), "domains": o.Domains(),
	})
	return Composed{ID: id, ThreadID: thread, To: o.To, Cc: o.Cc, Subject: o.Subject, Link: link(address, id), Account: address}, nil
}

// outgoing is the mail in names from address, and the thread a reply goes
// into: a reply's recipients and subject are those of the mail it
// answers, read with the person's own grant in the same account.
func (s *Service) outgoing(ctx context.Context, w google.Writer, in Outgoing, address string) (google.OutgoingMail, string, error) {
	if in.MailID == "" {
		o, err := newMail(in, address, s.Now())
		return o, "", err
	}
	read, ok, err := s.conns.ReachFor(ctx, w.PersonID, google.AccessPersonalMail, address)
	if err != nil {
		return google.OutgoingMail{}, "", err
	}
	if !ok {
		return google.OutgoingMail{}, "", fmt.Errorf(
			"%w: a reply reads the mail it answers; let Aiyori read your mail in %s under Settings → Connectors", google.ErrConflict, address)
	}
	m, err := s.Gmail.Mail(ctx, read.Access, address, in.MailID)
	if err != nil {
		return google.OutgoingMail{}, "", refused(err)
	}
	o, err := replyTo(m, address, in, s.Now())
	return o, m.ThreadID, err
}

// allow counts a mail against the person's limit l: a stolen key or a
// runaway run fills no mailbox and sends no flood.
func allow(ctx context.Context, l google.Limiter, w google.Writer, limited error) error {
	if l == nil {
		return nil
	}
	ok, _, err := l.Allow(ctx, w.PersonID.String())
	if err == nil && !ok {
		err = limited
	}
	return err
}

// replyTo is the reply in to m from the person at address, refused when
// it has nobody to answer.
func replyTo(m google.Mail, address string, in Outgoing, now time.Time) (google.OutgoingMail, error) {
	o := reply(m, address, in.Text, in.ReplyAll, now)
	if len(o.To) == 0 || len(o.To)+len(o.Cc) > maxRecipients {
		return google.OutgoingMail{}, google.Invalid("mailId", "a mail with someone to answer")
	}
	return o, nil
}

// reply is the answer to m from the person at address: to where m wants
// its answers (Reply-To), else to whom it came from (to its recipients
// when they sent it themselves), with everyone else it went to as copies
// when all are answered, never the person.
func reply(m google.Mail, address, text string, all bool, now time.Time) google.OutgoingMail {
	self := func(a google.MailAddress) bool { return strings.EqualFold(a.Email, address) }
	to := []google.MailAddress{m.From}
	if self(m.From) {
		to = slices.Clone(m.To)
	} else if wanted := slices.DeleteFunc(slices.Clone(m.ReplyTo), self); len(wanted) > 0 {
		to = unique(wanted)
	}
	var cc []google.MailAddress
	if all {
		cc = slices.Concat(m.To, m.Cc)
	}
	to = slices.DeleteFunc(to, self)
	cc = slices.DeleteFunc(cc, func(a google.MailAddress) bool {
		return self(a) || slices.ContainsFunc(to, func(t google.MailAddress) bool { return strings.EqualFold(t.Email, a.Email) })
	})
	o := google.OutgoingMail{
		From: google.MailAddress{Email: address}, To: to, Cc: unique(cc), Subject: google.ReplySubject(m.Subject), Date: now, Text: text,
	}
	if m.MessageID != "" {
		o.InReplyTo, o.References = m.MessageID, append(slices.Clone(m.References), m.MessageID)
	}
	return o
}

// unique are the addresses, each once.
func unique(as []google.MailAddress) []google.MailAddress {
	var out []google.MailAddress
	for _, a := range as {
		if !slices.ContainsFunc(out, func(o google.MailAddress) bool { return strings.EqualFold(o.Email, a.Email) }) {
			out = append(out, a)
		}
	}
	return out
}

// draftLink opens the draft in Gmail's composer, in the person's account.
func draftLink(address, mailID string) string {
	return "https://mail.google.com/mail/?authuser=" + url.QueryEscape(address) + "#drafts?compose=" + url.QueryEscape(mailID)
}

// Recipients are the addresses in reaches, lower case, as Send would
// send it: a reply's are those of the mail it answers, read with the
// person's own grant, so whom it reaches is known before it is sent.
func (s *Service) Recipients(ctx context.Context, w google.Writer, in Outgoing) ([]string, error) {
	if err := s.CheckPerson(ctx, w); err != nil {
		return nil, err
	}
	if err := in.check(); err != nil {
		return nil, err
	}
	send, ok, err := s.conns.ReachFor(ctx, w.PersonID, google.AccessPersonalMailSend, in.Account)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNoSend
	}
	o, _, err := s.outgoing(ctx, w, in, send.Account)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, a := range slices.Concat(o.To, o.Cc) {
		out = append(out, connectors.AccountAddress(a.Email))
	}
	return out, nil
}

// oneLineSubject reports whether a new mail's subject is 1 to maxSubject
// characters on one line, without invisible or direction characters.
func oneLineSubject(s string) bool {
	return s != "" && utf8.RuneCountInString(s) <= maxSubject && !strings.ContainsFunc(s, unicode.IsControl) && !module.Disguised(s)
}
