// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package smtp_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/textproto"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/smtp"
)

// branded is a mail as the letter writes it: text, HTML and the logo.
var branded = delivery.Mail{
	To: "person@example.org", FromName: "Data Insights", Subject: "Sie sind zu Data Insights eingeladen",
	Text: "Zeile eins\nhttps://chat.example/join#t", HTML: `<p>Zeile eins</p><img src="cid:logo@aiyori">`,
	Inline: []delivery.Inline{{ContentID: "logo@aiyori", Type: "image/png", Data: []byte("\x89PNG fake")}},
}

func TestAMailIsTextAndHTMLWithItsLogoInline(t *testing.T) {
	s, roots := newServer(t, false, false)
	if err := mailer(t, s, smtp.Implicit, roots).Send(t.Context(), branded); err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(strings.NewReader(s.sent()))
	if err != nil {
		t.Fatal(err)
	}
	parts := partsOf(t, msg.Header.Get("Content-Type"), msg.Body)
	if len(parts) != 2 || parts[0].kind != "text/plain" || parts[1].kind != "multipart/related" {
		t.Fatalf("alternative holds %v", kinds(parts))
	}
	if !strings.Contains(parts[0].text, "Zeile eins\r\nhttps://chat.example/join#t") {
		t.Errorf("text part %q", parts[0].text)
	}
	related := partsOf(t, parts[1].contentType, strings.NewReader(parts[1].raw))
	if len(related) != 2 || related[0].kind != "text/html" || related[1].kind != "image/png" {
		t.Fatalf("related holds %v", kinds(related))
	}
	if related[1].headerGet("Content-Id") != "<logo@aiyori>" || !strings.Contains(related[0].text, `src="cid:logo@aiyori"`) {
		t.Errorf("the HTML's cid does not name the image: %q, %q", related[1].headerGet("Content-Id"), related[0].text)
	}
	if related[1].text != "\x89PNG fake" || related[1].headerGet("Content-Disposition") != "inline" {
		t.Errorf("image %q, %q", related[1].text, related[1].headerGet("Content-Disposition"))
	}
}

func TestTheSenderIsTheWorkspaceUnlessTheOperatorNamedOne(t *testing.T) {
	for _, c := range []struct{ from, want string }{
		{"noreply@example.org", "Data Insights"},
		{"Aiyori <noreply@example.org>", "Aiyori"},
	} {
		s, roots := newServer(t, false, false)
		var d net.Dialer
		m, err := smtp.New(smtp.Config{Host: "127.0.0.1", Port: s.addr.Port, Mode: smtp.Implicit, From: c.from, Timeout: time.Minute}, roots, d.DialContext)
		if err != nil {
			t.Fatal(err)
		}
		if err := m.Send(t.Context(), branded); err != nil {
			t.Fatal(err)
		}
		msg, err := mail.ReadMessage(strings.NewReader(s.sent()))
		if err != nil {
			t.Fatal(err)
		}
		from, err := mail.ParseAddress(msg.Header.Get("From"))
		if err != nil || from.Name != c.want || from.Address != "noreply@example.org" {
			t.Errorf("SMTP_FROM %q: From %+v, %v", c.from, from, err)
		}
	}
}

func TestANameCannotAddAHeader(t *testing.T) {
	s, roots := newServer(t, false, false)
	m := branded
	m.FromName = "Evil\r\nBcc: x@example.org"
	var d net.Dialer
	cfg := smtp.Config{Host: "127.0.0.1", Port: s.addr.Port, Mode: smtp.Implicit, From: "noreply@example.org", Timeout: time.Minute}
	mailer, err := smtp.New(cfg, roots, d.DialContext)
	if err != nil {
		t.Fatal(err)
	}
	if err := mailer.Send(t.Context(), m); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(s.sent(), "\r\nBcc:") {
		t.Errorf("a header was injected through the sender's name:\n%s", s.sent())
	}
}

func TestTheConnectionHasItsOwnShortTimeout(t *testing.T) {
	var deadline, dialed time.Time
	refused := errors.New("dropped")
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		deadline, _ = ctx.Deadline()
		dialed = time.Now()
		return nil, refused
	}
	m, err := smtp.New(smtp.Config{
		Host: "mail.example.org", Port: 465, Mode: smtp.Implicit, From: "a@example.org",
		Timeout: time.Hour, DialTimeout: 3 * time.Second,
	}, nil, dial)
	if err != nil {
		t.Fatal(err)
	}
	failed := failures(t)
	err = m.Send(t.Context(), delivery.Mail{To: "person@example.org", Subject: "s", Text: "t"})
	if got := failures(t); got != failed+1 {
		t.Errorf("failed sends counted %v, want %v", got, failed+1)
	}
	if !errors.Is(err, refused) || deadline.IsZero() || deadline.Sub(dialed) > 3*time.Second {
		t.Errorf("dial's deadline %v after it dialed, %v", deadline.Sub(dialed), err)
	}
}

type mimePart struct {
	kind, contentType, text, raw string
	header                       map[string][]string
}

func (p mimePart) headerGet(k string) string { return textproto.MIMEHeader(p.header).Get(k) }

func kinds(parts []mimePart) []string {
	var out []string
	for _, p := range parts {
		out = append(out, p.kind)
	}
	return out
}

// partsOf reads a multipart body, each part decoded.
func partsOf(t *testing.T, contentType string, body io.Reader) []mimePart {
	t.Helper()
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		t.Fatal(err)
	}
	r := multipart.NewReader(body, params["boundary"])
	var out []mimePart
	for {
		p, err := r.NextRawPart()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(p)
		if err != nil {
			t.Fatal(err)
		}
		ct := p.Header.Get("Content-Type")
		kind, _, _ := mime.ParseMediaType(ct)
		text := string(raw)
		switch p.Header.Get("Content-Transfer-Encoding") {
		case "quoted-printable":
			decoded, err := io.ReadAll(quotedprintable.NewReader(bytes.NewReader(raw)))
			if err != nil {
				t.Fatal(err)
			}
			text = string(decoded)
		case "base64":
			decoded, err := io.ReadAll(base64Reader(raw))
			if err != nil {
				t.Fatal(err)
			}
			text = string(decoded)
		}
		out = append(out, mimePart{kind: kind, contentType: ct, text: text, raw: string(raw), header: p.Header})
	}
}

func base64Reader(raw []byte) io.Reader {
	return base64.NewDecoder(base64.StdEncoding, bytes.NewReader(bytes.ReplaceAll(raw, []byte("\r\n"), nil)))
}

// failures is the count of failed sends.
func failures(t *testing.T) float64 { t.Helper(); return sends(t, "failed") }

// sends is the count of sends with result.
func sends(t *testing.T, result string) float64 {
	t.Helper()
	var m dto.Metric
	if err := smtp.Sends().WithLabelValues(result).Write(&m); err != nil {
		t.Fatal(err)
	}
	return m.GetCounter().GetValue()
}

// Prometheus alerts on the counter's failures that last (MailFailing).
func TestFailingMailAlerts(t *testing.T) {
	rules, err := os.ReadFile("../../../../../deploy/compose/prometheus/rules.tmpl.yml")
	if err != nil {
		t.Fatal(err)
	}
	desc := smtp.Sends().WithLabelValues("failed").Desc().String()
	for _, want := range []string{"alert: MailFailing", `aiyori_mail_sends_total{result="failed"}`, `aiyori_mail_sends_total{result=~"sent|failed"}`} {
		if !strings.Contains(string(rules), want) {
			t.Errorf("the rules lack %s", want)
		}
	}
	if !strings.Contains(desc, `"aiyori_mail_sends_total"`) {
		t.Errorf("counter %s", desc)
	}
}

// Every result is there before the first mail, so the alert's rates
// exist; a gathered registry lists all three.
func TestEveryResultStartsAtZero(t *testing.T) {
	smtp.Sends()
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatal(err)
	}
	var results []string
	for _, f := range families {
		if f.GetName() != "aiyori_mail_sends_total" {
			continue
		}
		for _, m := range f.GetMetric() {
			for _, l := range m.GetLabel() {
				results = append(results, l.GetValue())
			}
		}
	}
	slices.Sort(results)
	if !slices.Equal(results, []string{"failed", "refused", "sent"}) {
		t.Errorf("results %v, want failed, refused and sent", results)
	}
}

// An answer about the mailbox is the address's fault: refused (not
// tried again, not counted as the server failing). Relaying denied, a
// login required or a 4xx is the server's: failed.
func TestARefusedRecipientIsNotAFailingServer(t *testing.T) {
	s, roots := newServer(t, false, false)
	m := mailer(t, s, smtp.Implicit, roots)
	for _, c := range []struct {
		to      string
		refused bool
	}{
		{"nobody@example.org", true}, // 550 5.1.1
		{"gone@example.org", true},   // 553, no enhanced status
		{"relay@example.org", false}, // 550 5.7.1
		{"login@example.org", false}, // 530 5.7.0
		{"busy@example.org", false},  // 451
	} {
		refused, failed := sends(t, "refused"), failures(t)
		err := m.Send(t.Context(), delivery.Mail{To: c.to, Subject: "s", Text: "t"})
		gotRefused, gotFailed := sends(t, "refused")-refused, failures(t)-failed
		if err == nil || errors.Is(err, delivery.ErrRefused) != c.refused || gotRefused+gotFailed != 1 || (gotRefused == 1) != c.refused {
			t.Errorf("%s: %v, refused %v, failed %v; want refused %v", c.to, err, gotRefused, gotFailed, c.refused)
		}
	}
}
