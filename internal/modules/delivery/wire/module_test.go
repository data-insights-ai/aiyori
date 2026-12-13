// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/wire"
	"github.com/data-insights-ai/aiyori/internal/outbox/outboxtest"
)

// build configures and builds the module on a core of nothing, and
// returns the background tasks it started.
func build(t *testing.T) (module.Provides, []string, error) {
	t.Helper()
	env := &module.Env{}
	b := wire.Module().Configure(env)
	if err := env.Err(); err != nil {
		return module.Provides{}, nil, err
	}
	var tasks []string
	core := module.Core{
		Events: outboxtest.Discard(), Logger: slog.New(slog.DiscardHandler), PublicURL: &url.URL{Scheme: "https", Host: "chat.example.org"},
		Egress:     egress.New(func(context.Context, string, int) (bool, error) { return false, nil }),
		Background: func(name string, _ func(context.Context) error) { tasks = append(tasks, name) },
	}
	p, err := b(core)
	return p, tasks, err
}

// Without its settings the module sends nothing: it implements notify's
// port, mails no account, hears nothing and runs no round. With a VAPID
// key and an SMTP server it hears new notifications and messages and
// identity's notices, mails recoveries and sends digests.
func TestPushAndMailAreOffUntilConfigured(t *testing.T) {
	p, tasks, err := build(t)
	if err != nil || p.Ports.Delivery == nil || p.Ports.AccountMail != nil || len(p.Hears) != 0 || len(p.Jobs) != 0 || len(tasks) != 0 || p.API == nil {
		t.Fatalf("unset: %+v, %v, %v", p, tasks, err)
	}

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "vapid")
	if err := os.WriteFile(file, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VAPID_PRIVATE_KEY_FILE", file)
	t.Setenv("SMTP_HOST", "mail.example.org")
	t.Setenv("SMTP_FROM", "Aiyori <aiyori@example.org>")
	t.Setenv("MAIL_RECIPIENT_ALLOWLIST", "tester@example.org, ")
	t.Setenv("DELIVERY_DIGEST_INTERVAL", "10ms")
	s := wire.ReadSettings(&module.Env{})
	if s.Mailer == nil || s.DigestEvery != 10*time.Millisecond {
		t.Fatalf("settings %+v", s)
	}
	// A test host mails only its testers: the setting reaches the mailer,
	// which refuses anyone else before it dials.
	if err := s.Mailer.Send(t.Context(), delivery.Mail{To: "customer@example.org", Subject: "s", Text: "t"}); !errors.Is(err, delivery.ErrConflict) {
		t.Errorf("mailed someone not on MAIL_RECIPIENT_ALLOWLIST: %v", err)
	}
	p, tasks, err = build(t)
	if err != nil || len(p.Hears) != 4 || p.Ports.AccountMail == nil || len(p.Jobs) != 1 || len(tasks) != 1 {
		t.Fatalf("configured: %+v, %v, %v", p.Hears, tasks, err)
	}

	t.Setenv("VAPID_SUBJECT", "http://example.org")
	if _, _, err := build(t); err == nil {
		t.Error("an http subject")
	}
	t.Setenv("SMTP_TLS", "none")
	if _, _, err := build(t); err == nil {
		t.Error("SMTP without TLS")
	}
}
