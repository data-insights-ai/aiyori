// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/webhooks"
)

func TestAnIncomingWebhookPostsAsItsAccount(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, _ := h.Member()
	c := h.Channel(alice, "deploys", chat.KindPrivate)
	w := h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Deploy bot"})
	m, err := h.Receive(t.Context(), w.ID, w.Secret, webhooks.IncomingMessage{Markdown: "**v1.2** is live"})
	if err != nil {
		t.Fatal(err)
	}
	if m.AuthorID != w.AccountID || m.Markdown != "**v1.2** is live" || m.ChannelID != c.ID {
		t.Errorf("message %+v", m)
	}
}

func TestAWrongTokenAndAnUnknownWebhookLookTheSame(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, _ := h.Member()
	c := h.Channel(alice, "deploys", chat.KindPublic)
	in := h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Bot"})
	out := h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindOutgoing, Name: "CI", URL: "https://ci.example.org/"})
	msg := webhooks.IncomingMessage{Markdown: "hi"}
	for name, call := range map[string]func() error{
		"wrong token":   func() error { _, err := h.Receive(t.Context(), in.ID, in.Secret+"x", msg); return err },
		"no token":      func() error { _, err := h.Receive(t.Context(), in.ID, "", msg); return err },
		"unknown":       func() error { _, err := h.Receive(t.Context(), uuid.NewV7(), in.Secret, msg); return err },
		"outgoing kind": func() error { _, err := h.Receive(t.Context(), out.ID, out.Secret, msg); return err },
	} {
		if err := call(); !errors.Is(err, integrations.ErrBadToken) {
			t.Errorf("%s: %v, want ErrBadToken", name, err)
		}
	}
	rotated, err := h.Webhooks.RotateWebhookSecret(alice, in.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Receive(t.Context(), in.ID, in.Secret, msg); !errors.Is(err, integrations.ErrBadToken) {
		t.Errorf("the old token after rotating: %v", err)
	}
	if _, err := h.Receive(t.Context(), in.ID, rotated.Secret, msg); err != nil {
		t.Errorf("the new token: %v", err)
	}
}

type countingLimiter struct{ left int }

func (l *countingLimiter) Allow(context.Context, string) (bool, time.Duration, error) {
	l.left--
	return l.left >= 0, time.Second, nil
}

func TestAnIncomingWebhookIsRateLimited(t *testing.T) {
	h := integrationstest.NewHarness(t, integrations.WithLimiter(&countingLimiter{left: 1}))
	alice, _ := h.Member()
	c := h.Channel(alice, "deploys", chat.KindPublic)
	w := h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Bot"})
	msg := webhooks.IncomingMessage{Markdown: "hi"}
	if _, err := h.Receive(t.Context(), w.ID, w.Secret, msg); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Receive(t.Context(), w.ID, w.Secret, msg); !errors.Is(err, integrations.ErrRateLimited) {
		t.Errorf("over the limit: %v", err)
	}
}

func TestAnIncomingWebhookAttachesFilesFetchedByURL(t *testing.T) {
	h := integrationstest.NewHarness(t)
	h.Fetcher["https://files.example.org/report.txt"] = "all green"
	alice, _ := h.Member()
	c := h.Channel(alice, "deploys", chat.KindPublic)
	w := h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Bot"})
	m, err := h.Receive(t.Context(), w.ID, w.Secret, webhooks.IncomingMessage{
		Files: []webhooks.FileRef{{URL: "https://files.example.org/report.txt", Name: "report.txt"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Attachments) != 1 || m.Attachments[0].Name != "report.txt" || m.Attachments[0].UploaderID != w.AccountID {
		t.Errorf("attachments %+v", m.Attachments)
	}
	_, err = h.Receive(t.Context(), w.ID, w.Secret, webhooks.IncomingMessage{
		Markdown: "x", Files: []webhooks.FileRef{{URL: "http://169.254.169.254/latest/meta-data?token=abc"}},
	})
	if !errors.Is(err, integrations.ErrInvalidInput) || errors.Is(err, egress.ErrBlocked) {
		t.Errorf("a refused address: %v, want ErrInvalidInput without the cause", err)
	}
	if err != nil && strings.Contains(err.Error(), "abc") {
		t.Errorf("the error shows the URL's query: %v", err)
	}
	// Each error names the request's own field, files, not the cards'
	// attachments.
	if err == nil || !strings.Contains(err.Error(), "files: ") {
		t.Errorf("a refused address names no files: %v", err)
	}
	_, err = h.Receive(t.Context(), w.ID, w.Secret, webhooks.IncomingMessage{Files: []webhooks.FileRef{{URL: "ftp://files.example.org/a"}}})
	if !errors.Is(err, integrations.ErrInvalidInput) || !strings.Contains(err.Error(), "files[0].url") {
		t.Errorf("an address that is no https one: %v", err)
	}
	_, err = h.Receive(t.Context(), w.ID, w.Secret, webhooks.IncomingMessage{Files: make([]webhooks.FileRef, webhooks.MaxWebhookFiles+1)})
	if !errors.Is(err, integrations.ErrInvalidInput) || !strings.Contains(err.Error(), "files: at most") {
		t.Errorf("too many files: %v", err)
	}
}
