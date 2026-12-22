// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package smtp sends the delivery module's mail (delivery.Mailer) through the
// operator's SMTP server, over TLS only: implicit TLS (port 465) or
// STARTTLS, which must succeed before anything else is said. The
// connection is dialed through the egress guard (ADR 0013).
package smtp

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/bds421/rho-kit/core/v2/redact"
	"github.com/bds421/rho-kit/observability/v2/promutil"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
)

// ErrNotAllowed: the recipient is not on MAIL_RECIPIENT_ALLOWLIST.
var ErrNotAllowed = fmt.Errorf("%w: %w: mail: the recipient is not on MAIL_RECIPIENT_ALLOWLIST", delivery.ErrConflict, delivery.ErrRefused)

// errNamed: the recipient is an address with a name.
var errNamed = errors.New("a name beside the address")

// Mode is how TLS starts.
type Mode string

// The modes; there is no mode without TLS.
const (
	Implicit Mode = "implicit"
	StartTLS Mode = "starttls"
)

// Config is the operator's server (SMTP_*).
type Config struct {
	Host     string
	Port     int
	Mode     Mode
	Username string
	Password string
	// From is the sender's address.
	From string
	// Timeout bounds one mail, the connection included; DialTimeout the
	// connection alone, short, as a host that drops the port (many block
	// 25 and 465) would otherwise hold the worker for all of Timeout.
	Timeout     time.Duration
	DialTimeout time.Duration
	// Allowlist, when set, are the only addresses mail may go to
	// (MAIL_RECIPIENT_ALLOWLIST): a test host lists its testers, so no
	// one else ever gets mail from it.
	Allowlist []string
}

// The defaults of Config's timeouts.
const (
	DefaultTimeout     = 30 * time.Second
	DefaultDialTimeout = 5 * time.Second
)

// Dialer opens a connection; the api passes the egress guard's.
type Dialer func(ctx context.Context, network, addr string) (net.Conn, error)

// Mailer implements delivery.Mailer.
type Mailer struct {
	cfg   Config
	from  *mail.Address
	tls   *tls.Config
	dial  Dialer
	sends *prometheus.CounterVec
}

// New checks cfg and returns a mailer that dials with dial.
func New(cfg Config, tlsConfig *tls.Config, dial Dialer) (*Mailer, error) {
	from, err := mail.ParseAddress(cfg.From)
	if err != nil {
		return nil, redact.WrapSafe("SMTP_FROM", err)
	}
	if cfg.Host == "" || cfg.Port <= 0 || cfg.Port > 65535 {
		return nil, redact.Safe("SMTP_HOST and SMTP_PORT name the server")
	}
	if cfg.Mode != Implicit && cfg.Mode != StartTLS {
		return nil, redact.Safef("SMTP_TLS must be %s or %s", Implicit, StartTLS)
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultTimeout
	}
	if cfg.DialTimeout <= 0 || cfg.DialTimeout > cfg.Timeout {
		cfg.DialTimeout = min(DefaultDialTimeout, cfg.Timeout)
	}
	t := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: cfg.Host}
	if tlsConfig != nil {
		t = tlsConfig.Clone()
		t.ServerName, t.MinVersion = cfg.Host, max(t.MinVersion, tls.VersionTLS12)
	}
	return &Mailer{cfg: cfg, from: from, tls: t, dial: dial, sends: Sends()}, nil
}

// Send implements delivery.Mailer.
func (m *Mailer) Send(ctx context.Context, msg delivery.Mail) error {
	to, err := mail.ParseAddress(msg.To)
	if err != nil || to.Name != "" {
		return fmt.Errorf("%w: smtp: not an address: %w", delivery.ErrRefused, cmp.Or(err, errNamed))
	}
	if len(m.cfg.Allowlist) > 0 && !slices.ContainsFunc(m.cfg.Allowlist, func(a string) bool { return strings.EqualFold(strings.TrimSpace(a), to.Address) }) {
		return ErrNotAllowed
	}
	body, err := m.message(to, msg)
	if err != nil {
		return err
	}
	err = m.send(ctx, to.Address, body)
	result := "sent"
	switch {
	case errors.Is(err, delivery.ErrRefused):
		result = "refused"
	case err != nil:
		result = "failed"
	}
	m.sends.WithLabelValues(result).Inc()
	return err
}

// send talks to the server within the mail's timeout.
func (m *Mailer) send(ctx context.Context, to string, body []byte) error {
	ctx, cancel := context.WithTimeout(ctx, m.cfg.Timeout)
	defer cancel()
	c, err := m.connect(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }() // Quit below reports what matters
	if err := m.deliver(c, to, body); err != nil {
		return err
	}
	_ = c.Quit() // the server took the mail: an error of the goodbye would have it sent again
	return nil
}

// Sends counts the mails handed to the SMTP server, by result: sent;
// refused, the server answered that the mailbox does not exist or takes
// no mail (a wrong address, not the server's fault: refused); or failed, the server took no mail (no
// connection, TLS, authentication, a temporary refusal).
// deploy/compose/prometheus's rules alert on failures that last
// (MailFailing). Every result starts at 0, so the rate of each exists
// before the first mail.
func Sends() *prometheus.CounterVec {
	sends := promutil.MustRegisterOrGet(prometheus.DefaultRegisterer, prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "aiyori_mail_sends_total",
		Help: "Mails handed to the SMTP server, by result: sent, refused (the mailbox, 5.1.x or 550/551/553) or failed.",
	}, []string{"result"}))
	for _, result := range []string{"sent", "refused", "failed"} {
		sends.WithLabelValues(result)
	}
	return sends
}

// connect opens the connection and has TLS up before it returns.
func (m *Mailer) connect(ctx context.Context) (*smtp.Client, error) {
	dialCtx, cancel := context.WithTimeout(ctx, m.cfg.DialTimeout)
	conn, err := m.dial(dialCtx, "tcp", net.JoinHostPort(m.cfg.Host, strconv.Itoa(m.cfg.Port)))
	cancel()
	if err != nil {
		return nil, fmt.Errorf("smtp: connect: %w", err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline) // a conn that cannot keep it ends with ctx's timeout anyway
	}
	if m.cfg.Mode == Implicit {
		conn = tls.Client(conn, m.tls)
	}
	c, err := smtp.NewClient(conn, m.cfg.Host)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("smtp: greeting: %w", err)
	}
	if m.cfg.Mode == StartTLS {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			_ = c.Close()
			return nil, errors.New("smtp: the server offers no STARTTLS")
		}
		if err := c.StartTLS(m.tls); err != nil {
			_ = c.Close()
			return nil, fmt.Errorf("smtp: STARTTLS: %w", err)
		}
	}
	return c, nil
}

func (m *Mailer) deliver(c *smtp.Client, to string, body []byte) error {
	if m.cfg.Username != "" {
		if err := c.Auth(smtp.PlainAuth("", m.cfg.Username, m.cfg.Password, m.cfg.Host)); err != nil {
			return fmt.Errorf("smtp: auth: %w", err)
		}
	}
	if err := c.Mail(m.from.Address); err != nil {
		return fmt.Errorf("smtp: MAIL FROM: %w", err)
	}
	if err := c.Rcpt(to); err != nil {
		if refused(err) {
			return fmt.Errorf("%w: smtp: RCPT TO: %w", delivery.ErrRefused, err)
		}
		return fmt.Errorf("smtp: RCPT TO: %w", err)
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("smtp: DATA: %w", err)
	}
	if _, err := w.Write(body); err != nil {
		return fmt.Errorf("smtp: write: %w", err)
	}
	return w.Close()
}

// message is the mail as RFC 5322 text, every header encoded so no line
// can be injected: UTF-8 plain text, quoted printable, and with HTML a
// multipart/alternative of the text and the HTML, which a
// multipart/related holds together with its inline images (RFC 2387), so
// a client that shows text only never lists the logo as an attachment.
func (m *Mailer) message(to *mail.Address, msg delivery.Mail) ([]byte, error) {
	id := make([]byte, 16)
	_, _ = rand.Read(id) // crypto/rand never fails
	content, body, err := contentOf(msg)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	for _, h := range [][2]string{
		{"From", m.sender(msg.FromName)},
		{"To", to.String()},
		{"Subject", mime.QEncoding.Encode("utf-8", oneLine(msg.Subject))},
		{"Date", time.Now().UTC().Format(time.RFC1123Z)},
		{"Message-ID", "<" + hex.EncodeToString(id) + "@" + m.cfg.Host + ">"},
		{"Auto-Submitted", "auto-generated"},
		{"MIME-Version", "1.0"},
	} {
		b.WriteString(h[0] + ": " + h[1] + "\r\n")
	}
	writeHeader(&b, content)
	b.WriteString("\r\n")
	b.Write(body)
	return b.Bytes(), nil
}

// sender is the From header: SMTP_FROM's address under its own name when
// the operator gave it one, which wins, else under name (the
// workspace's).
func (m *Mailer) sender(name string) string {
	from := *m.from
	if from.Name == "" {
		from.Name = oneLine(name)
	}
	return from.String()
}

// oneLine is s without line breaks or other control characters.
func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

// contentOf is the headers and body of the mail's content.
func contentOf(msg delivery.Mail) (textproto.MIMEHeader, []byte, error) {
	text, err := qpPart("text/plain", msg.Text)
	if err != nil || msg.HTML == "" {
		return text.header, text.body, err
	}
	html, err := qpPart("text/html", msg.HTML)
	if err != nil {
		return nil, nil, err
	}
	if len(msg.Inline) > 0 {
		parts := []part{html}
		for _, img := range msg.Inline {
			parts = append(parts, inlinePart(img))
		}
		if html, err = multipartOf("related", `; type="text/html"`, parts); err != nil {
			return nil, nil, err
		}
	}
	alt, err := multipartOf("alternative", "", []part{text, html})
	return alt.header, alt.body, err
}

// part is one MIME part: its headers and its encoded body.
type part struct {
	header textproto.MIMEHeader
	body   []byte
}

// qpPart is UTF-8 text with CRLF line ends, quoted printable.
func qpPart(kind, s string) (part, error) {
	var b bytes.Buffer
	w := quotedprintable.NewWriter(&b)
	normalized := strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\r\n")
	if _, err := w.Write([]byte(normalized)); err != nil {
		return part{}, err
	}
	if err := w.Close(); err != nil {
		return part{}, err
	}
	h := textproto.MIMEHeader{}
	h.Set("Content-Type", kind+`; charset="utf-8"`)
	h.Set("Content-Transfer-Encoding", "quoted-printable")
	return part{h, b.Bytes()}, nil
}

// inlinePart is an image the HTML shows as cid:ContentID, base64 in
// lines of 76 characters.
func inlinePart(img delivery.Inline) part {
	h := textproto.MIMEHeader{}
	h.Set("Content-Type", img.Type)
	h.Set("Content-Transfer-Encoding", "base64")
	h.Set("Content-ID", "<"+oneLine(img.ContentID)+">")
	h.Set("Content-Disposition", "inline")
	encoded := base64.StdEncoding.EncodeToString(img.Data)
	var b bytes.Buffer
	for len(encoded) > 76 {
		b.WriteString(encoded[:76] + "\r\n")
		encoded = encoded[76:]
	}
	b.WriteString(encoded + "\r\n")
	return part{h, b.Bytes()}
}

// multipartOf is the parts as one multipart of subtype.
func multipartOf(subtype, params string, parts []part) (part, error) {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for _, p := range parts {
		pw, err := w.CreatePart(p.header)
		if err != nil {
			return part{}, err
		}
		if _, err := pw.Write(p.body); err != nil {
			return part{}, err
		}
	}
	if err := w.Close(); err != nil {
		return part{}, err
	}
	h := textproto.MIMEHeader{}
	h.Set("Content-Type", "multipart/"+subtype+`; boundary="`+w.Boundary()+`"`+params)
	return part{h, b.Bytes()}, nil
}

// writeHeader writes h in a fixed order, so a mail's headers read the same
// every time.
func writeHeader(b *bytes.Buffer, h textproto.MIMEHeader) {
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		for _, v := range h[k] {
			b.WriteString(k + ": " + v + "\r\n")
		}
	}
}
