// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package smtp_test

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/smtp"
)

// server is a fake SMTP server on loopback that keeps what it was sent;
// no mail leaves the test.
type server struct {
	addr     *net.TCPAddr
	starttls bool
	offerTLS bool
	// hangsUp closes the connection once it took a mail, without answering QUIT.
	hangsUp bool
	tls     *tls.Config
	mu      sync.Mutex
	data    string
	auth    string
}

func newServer(t *testing.T, starttls, offerTLS bool) (*server, *tls.Config) {
	t.Helper()
	certs := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(certs.Close)
	client := certs.Client().Transport.(*http.Transport).TLSClientConfig
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	s := &server{addr: ln.Addr().(*net.TCPAddr), starttls: starttls, offerTLS: offerTLS, tls: certs.TLS}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(conn)
		}
	}()
	return s, &tls.Config{RootCAs: client.RootCAs, MinVersion: tls.VersionTLS12}
}

// session is one connection to the fake server.
type session struct {
	s    *server
	conn net.Conn
	r    *bufio.Reader
}

func (c *session) say(line string) { _, _ = c.conn.Write([]byte(line + "\r\n")) }

func (s *server) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	if !s.starttls {
		conn = tls.Server(conn, s.tls)
	}
	c := &session{s: s, conn: conn, r: bufio.NewReader(conn)}
	c.say("220 fake")
	for {
		line, err := c.r.ReadString('\n')
		if err != nil || !c.answer(line) {
			return
		}
	}
}

// answer answers one command; false ends the session.
func (c *session) answer(line string) bool {
	cmd := strings.ToUpper(strings.TrimSpace(line))
	switch {
	case strings.HasPrefix(cmd, "EHLO"):
		c.say("250-fake")
		if c.s.starttls && c.s.offerTLS {
			c.say("250-STARTTLS")
		}
		c.say("250 AUTH PLAIN")
	case cmd == "STARTTLS":
		c.say("220 go")
		c.conn = tls.Server(c.conn, c.s.tls)
		c.r = bufio.NewReader(c.conn)
	case strings.HasPrefix(cmd, "AUTH"):
		c.s.mu.Lock()
		c.s.auth = strings.TrimSpace(line)
		c.s.mu.Unlock()
		c.say("235 ok")
	case cmd == "DATA":
		c.say("354 go")
		c.data()
		c.say("250 ok")
		return !c.s.hangsUp
	case strings.HasPrefix(cmd, "RCPT TO:<NOBODY@"):
		c.say("550 5.1.1 no such user")
	case strings.HasPrefix(cmd, "RCPT TO:<RELAY@"):
		c.say("550 5.7.1 relaying denied")
	case strings.HasPrefix(cmd, "RCPT TO:<LOGIN@"):
		c.say("530 5.7.0 authentication required")
	case strings.HasPrefix(cmd, "RCPT TO:<GONE@"):
		c.say("553 mailbox name not allowed")
	case strings.HasPrefix(cmd, "RCPT TO:<BUSY@"):
		c.say("451 4.3.0 try again later")
	case cmd == "QUIT":
		c.say("221 bye")
		return false
	default:
		c.say("250 ok")
	}
	return true
}

func (c *session) data() {
	var b strings.Builder
	for {
		l, err := c.r.ReadString('\n')
		if err != nil || l == ".\r\n" {
			break
		}
		b.WriteString(l)
	}
	c.s.mu.Lock()
	c.s.data = b.String()
	c.s.mu.Unlock()
}

func (s *server) sent() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data
}

func mailer(t *testing.T, s *server, mode smtp.Mode, roots *tls.Config) *smtp.Mailer {
	t.Helper()
	var d net.Dialer
	m, err := smtp.New(smtp.Config{
		Host: "127.0.0.1", Port: s.addr.Port, Mode: mode, Username: "aiyori", Password: "secret",
		From: "Aiyori <aiyori@example.org>", Timeout: time.Minute, // only a hang reaches it
	}, roots, d.DialContext)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestImplicitTLSSendsAPlainTextMail(t *testing.T) {
	s, roots := newServer(t, false, false)
	err := mailer(t, s, smtp.Implicit, roots).Send(t.Context(), delivery.Mail{
		To: "person@example.org", Subject: "Ihre ungelesenen Einträge\r\nBcc: x@example.org", Text: "Zeile eins\nZeile zwei",
	})
	if err != nil {
		t.Fatal(err)
	}
	data := s.sent()
	for _, want := range []string{
		"To: <person@example.org>\r\n", "Subject: =?utf-8?q?", "Content-Type: text/plain; charset=\"utf-8\"",
		"Auto-Submitted: auto-generated", "Zeile eins\r\nZeile zwei",
	} {
		if !strings.Contains(data, want) {
			t.Errorf("mail lacks %q:\n%s", want, data)
		}
	}
	if strings.Contains(data, "\r\nBcc:") {
		t.Errorf("a header was injected through the subject:\n%s", data)
	}
}

func TestStartTLSIsRequired(t *testing.T) {
	s, roots := newServer(t, true, true)
	if err := mailer(t, s, smtp.StartTLS, roots).Send(t.Context(), delivery.Mail{To: "person@example.org", Subject: "s", Text: "t"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.sent(), "Subject: s") {
		t.Errorf("not sent over STARTTLS: %q", s.sent())
	}
	plain, roots := newServer(t, true, false)
	err := mailer(t, plain, smtp.StartTLS, roots).Send(t.Context(), delivery.Mail{To: "person@example.org", Subject: "s", Text: "t"})
	if err == nil || plain.sent() != "" || plain.authed() != "" {
		t.Errorf("a server without STARTTLS got the mail or the password: %v", err)
	}
}

func TestAnUntrustedCertificateIsRefused(t *testing.T) {
	s, _ := newServer(t, false, false)
	err := mailer(t, s, smtp.Implicit, nil).Send(t.Context(), delivery.Mail{To: "person@example.org", Subject: "s", Text: "t"})
	if err == nil || s.sent() != "" {
		t.Errorf("sent to a server whose certificate is not trusted: %v", err)
	}
}

func TestConfigAndRecipientAreChecked(t *testing.T) {
	var d net.Dialer
	for _, cfg := range []smtp.Config{
		{Host: "mail.example.org", Port: 465, Mode: smtp.Implicit, From: "not an address"},
		{Host: "", Port: 465, Mode: smtp.Implicit, From: "a@example.org"},
		{Host: "mail.example.org", Port: 25, Mode: "plain", From: "a@example.org"},
	} {
		if _, err := smtp.New(cfg, nil, d.DialContext); err == nil {
			t.Errorf("accepted %+v", cfg)
		}
	}
	s, roots := newServer(t, false, false)
	err := mailer(t, s, smtp.Implicit, roots).Send(context.Background(), delivery.Mail{To: "Eve <eve@example.org>, x@example.org", Subject: "s", Text: "t"})
	if err == nil {
		t.Error("sent to a list of addresses")
	}
}

func (s *server) authed() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.auth
}

func TestTheAllowlistKeepsEveryoneElseOut(t *testing.T) {
	s, roots := newServer(t, false, false)
	var d net.Dialer
	m, err := smtp.New(smtp.Config{
		Host: "127.0.0.1", Port: s.addr.Port, Mode: smtp.Implicit, From: "aiyori@example.org", Timeout: time.Minute, // only a hang reaches it
		Allowlist: []string{"Tester@Example.org"},
	}, roots, d.DialContext)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Send(t.Context(), delivery.Mail{To: "customer@example.org", Subject: "s", Text: "t"}); !errors.Is(err, smtp.ErrNotAllowed) || s.sent() != "" {
		t.Errorf("mail to someone not listed: %v, %q", err, s.sent())
	}
	if err := m.Send(t.Context(), delivery.Mail{To: "tester@example.org", Subject: "s", Text: "t"}); err != nil || s.sent() == "" {
		t.Errorf("mail to the listed tester: %v", err)
	}
}

// A mail the server took is sent, whatever becomes of the connection
// after: failed, its sender would send it again.
func TestAMailTheServerTookIsSentWithoutAGoodbye(t *testing.T) {
	s, roots := newServer(t, false, false)
	s.hangsUp = true
	err := mailer(t, s, smtp.Implicit, roots).Send(t.Context(), delivery.Mail{To: "person@example.org", Subject: "s", Text: "t"})
	if err != nil || !strings.Contains(s.sent(), "Subject: s") {
		t.Errorf("the mail taken counts as not sent: %v, %q", err, s.sent())
	}
}

// What is no address is refused for good, as nothing mends it.
func TestWhatIsNoAddressIsRefusedForGood(t *testing.T) {
	s, roots := newServer(t, false, false)
	for _, to := range []string{"", "nobody", "Eve <eve@example.org>"} {
		err := mailer(t, s, smtp.Implicit, roots).Send(t.Context(), delivery.Mail{To: to, Subject: "s", Text: "t"})
		if !errors.Is(err, delivery.ErrRefused) {
			t.Errorf("%q: %v", to, err)
		}
	}
}
