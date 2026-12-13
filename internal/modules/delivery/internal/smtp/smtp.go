// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package smtp sends the delivery module's mail (delivery.Mailer) through the
// operator's SMTP server, over TLS only: implicit TLS (port 465) or
// STARTTLS, which must succeed before anything else is said. The
// connection is dialed through the egress guard (ADR 0013).
package smtp

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
)

// ErrNotAllowed: the recipient is not on MAIL_RECIPIENT_ALLOWLIST.
var ErrNotAllowed = fmt.Errorf("%w: mail: the recipient is not on MAIL_RECIPIENT_ALLOWLIST", delivery.ErrConflict)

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
	// Timeout bounds one mail, the connection included.
	Timeout time.Duration
	// Allowlist, when set, are the only addresses mail may go to
	// (MAIL_RECIPIENT_ALLOWLIST): a test host lists its testers, so no
	// one else ever gets mail from it.
	Allowlist []string
}

// Dialer opens a connection; the api passes the egress guard's.
type Dialer func(ctx context.Context, network, addr string) (net.Conn, error)

// Mailer implements delivery.Mailer.
type Mailer struct {
	cfg  Config
	from *mail.Address
	tls  *tls.Config
	dial Dialer
}

// New checks cfg and returns a mailer that dials with dial.
func New(cfg Config, tlsConfig *tls.Config, dial Dialer) (*Mailer, error) {
	from, err := mail.ParseAddress(cfg.From)
	if err != nil {
		return nil, fmt.Errorf("SMTP_FROM: %w", err)
	}
	if cfg.Host == "" || cfg.Port <= 0 || cfg.Port > 65535 {
		return nil, errors.New("SMTP_HOST and SMTP_PORT name the server")
	}
	if cfg.Mode != Implicit && cfg.Mode != StartTLS {
		return nil, fmt.Errorf("SMTP_TLS must be %s or %s", Implicit, StartTLS)
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 30 * time.Second
	}
	t := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: cfg.Host}
	if tlsConfig != nil {
		t = tlsConfig.Clone()
		t.ServerName, t.MinVersion = cfg.Host, max(t.MinVersion, tls.VersionTLS12)
	}
	return &Mailer{cfg: cfg, from: from, tls: t, dial: dial}, nil
}

// Send implements delivery.Mailer.
func (m *Mailer) Send(ctx context.Context, msg delivery.Mail) error {
	to, err := mail.ParseAddress(msg.To)
	if err != nil || to.Name != "" {
		return fmt.Errorf("smtp: not an address: %w", err)
	}
	if len(m.cfg.Allowlist) > 0 && !slices.ContainsFunc(m.cfg.Allowlist, func(a string) bool { return strings.EqualFold(strings.TrimSpace(a), to.Address) }) {
		return ErrNotAllowed
	}
	body, err := m.message(to, msg)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, m.cfg.Timeout)
	defer cancel()
	c, err := m.connect(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }() // Quit below reports what matters
	if err := m.deliver(c, to.Address, body); err != nil {
		return err
	}
	return c.Quit()
}

// connect opens the connection and has TLS up before it returns.
func (m *Mailer) connect(ctx context.Context) (*smtp.Client, error) {
	conn, err := m.dial(ctx, "tcp", net.JoinHostPort(m.cfg.Host, strconv.Itoa(m.cfg.Port)))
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

// message is the mail as RFC 5322 text: UTF-8 plain text, quoted
// printable, the subject encoded, so no header line can be injected.
func (m *Mailer) message(to *mail.Address, msg delivery.Mail) ([]byte, error) {
	id := make([]byte, 16)
	_, _ = rand.Read(id) // crypto/rand never fails
	var b bytes.Buffer
	for _, h := range [][2]string{
		{"From", m.from.String()},
		{"To", to.String()},
		{"Subject", mime.QEncoding.Encode("utf-8", strings.ReplaceAll(msg.Subject, "\n", " "))},
		{"Date", time.Now().UTC().Format(time.RFC1123Z)},
		{"Message-ID", "<" + hex.EncodeToString(id) + "@" + m.cfg.Host + ">"},
		{"Auto-Submitted", "auto-generated"},
		{"MIME-Version", "1.0"},
		{"Content-Type", `text/plain; charset="utf-8"`},
		{"Content-Transfer-Encoding", "quoted-printable"},
	} {
		b.WriteString(h[0] + ": " + h[1] + "\r\n")
	}
	b.WriteString("\r\n")
	w := quotedprintable.NewWriter(&b)
	if _, err := w.Write([]byte(strings.ReplaceAll(msg.Text, "\n", "\r\n"))); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
