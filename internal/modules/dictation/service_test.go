// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package dictation_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"uuid"

	"github.com/bds421/rho-kit/crypto/v2/envelope"
	"github.com/bds421/rho-kit/crypto/v2/envelope/kekstatic"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/dictation"
	"github.com/data-insights-ai/aiyori/internal/modules/dictation/dictationtest"
)

type harness struct {
	service *dictation.Service
	store   *dictationtest.Store
	stt     *dictationtest.Transcriber
	log     *audittest.Recorder
	lines   *bytes.Buffer
	member  context.Context
	admin   context.Context
}

func newHarness(t *testing.T, demo bool) harness {
	t.Helper()
	kek, err := kekstatic.NewKEK("test", bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	h := harness{store: &dictationtest.Store{}, stt: &dictationtest.Transcriber{Text: "  Hello there \n"}, log: &audittest.Recorder{}, lines: &bytes.Buffer{}}
	h.service = dictation.NewService(dictation.Ports{
		Store: h.store, Transcriber: h.stt, Sealer: envelope.NewBox(kek, "test"), Audit: h.log,
		Recordings: &dictationtest.Limiter{Max: 2}, Logger: slog.New(slog.NewTextHandler(h.lines, nil)), Demo: demo,
	})
	h.member = identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleMember})
	h.admin = identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin})
	return h
}

// webm is the start of a WebM recording, as MediaRecorder writes one.
var webm = []byte{0x1A, 0x45, 0xDF, 0xA3, 0x9F, 0x42, 0x86, 0x81}

func (h harness) useService(t *testing.T, key string) {
	t.Helper()
	_, err := h.service.Update(h.admin, dictation.Change{
		Mode: new(dictation.ModeService), BaseURL: new("https://api.example.org/v1/"), Model: new("whisper-1"), Key: new(key),
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A new workspace dictates in the browser; nothing goes through the server.
func TestANewWorkspaceDictatesInTheBrowser(t *testing.T) {
	h := newHarness(t, false)
	if s, err := h.service.Settings(h.member); err != nil || s.Mode != dictation.ModeBrowser || s.KeySet || s.BaseURL != "" {
		t.Errorf("settings %+v, %v", s, err)
	}
	if _, err := h.service.Transcribe(h.member, webm, "en"); !errors.Is(err, dictation.ErrNotFound) {
		t.Errorf("transcribe in browser mode: %v, want ErrNotFound", err)
	}
	if len(h.stt.Requests()) != 0 {
		t.Error("the service was called")
	}
}

// Only an admin changes the settings; the key is sealed, never shown,
// bound to the address, and the audit names the fields alone.
func TestAnAdminChoosesTheServiceAndItsKeyIsSealed(t *testing.T) {
	h := newHarness(t, false)
	if _, err := h.service.Update(h.member, dictation.Change{Mode: new(dictation.ModeOff)}); !errors.Is(err, dictation.ErrForbidden) {
		t.Errorf("a member: %v, want ErrForbidden", err)
	}
	if _, err := h.service.Update(h.admin, dictation.Change{Mode: new(dictation.ModeService)}); !errors.Is(err, dictation.ErrInvalidInput) {
		t.Errorf("service without an address: %v, want ErrInvalidInput", err)
	}
	h.useService(t, "sk-secret-key")
	s, _ := h.service.Settings(h.admin)
	if s.Mode != dictation.ModeService || s.Host != "api.example.org" || !s.Full ||
		s.BaseURL != "https://api.example.org/v1" || s.Model != "whisper-1" || !s.KeySet {
		t.Errorf("an admin's settings %+v", s)
	}
	// Everyone else learns where a recording goes, not the address's path or the model.
	if s, _ := h.service.Settings(h.member); s != (dictation.Settings{Mode: dictation.ModeService, Host: "api.example.org"}) {
		t.Errorf("a member's settings %+v", s)
	}
	stored, _ := h.store.Config(t.Context())
	if bytes.Contains(stored.SealedKey, []byte("sk-secret-key")) {
		t.Error("the key is stored in the clear")
	}
	entries := h.log.Entries()
	if len(entries) != 1 || entries[0].Action != audit.DictationSettingsUpdated || entries[0].Details["fields"] != "baseUrl,model,key,mode" ||
		strings.Contains(entries[0].Details["fields"], "sk-") {
		t.Errorf("audit %+v", entries)
	}
	// A new address drops the key sealed for the old one.
	if s, err := h.service.Update(h.admin, dictation.Change{BaseURL: new("https://other.example.org")}); err != nil || s.KeySet {
		t.Errorf("a new address: %+v, %v", s, err)
	}
	for _, bad := range []string{"ftp://x", "https://user:pw@x", "https://x/?q=1", "https://x/#f", "not a url"} {
		if _, err := h.service.Update(h.admin, dictation.Change{BaseURL: new(bad)}); !errors.Is(err, dictation.ErrInvalidInput) {
			t.Errorf("%q: %v, want ErrInvalidInput", bad, err)
		}
	}
	if _, err := h.service.Update(h.admin, dictation.Change{Mode: new(dictation.Mode("cloud"))}); !errors.Is(err, dictation.ErrInvalidInput) {
		t.Errorf("an unknown mode: %v", err)
	}
	if s, err := h.service.Update(h.admin, dictation.Change{Mode: new(dictation.ModeOff)}); err != nil || s.Mode != dictation.ModeOff || h.store.Changes() != 3 {
		t.Errorf("off: %+v, %v, %d changes", s, err, h.store.Changes())
	}
}

// A recording goes with the key, model, language and its detected
// format; the log has sizes and times, never the text.
func TestARecordingGoesToTheServiceAndTheTextComesBack(t *testing.T) {
	h := newHarness(t, false)
	h.useService(t, "sk-secret-key")
	text, err := h.service.Transcribe(h.member, webm, "de")
	if err != nil || text != "Hello there" {
		t.Fatalf("%q, %v", text, err)
	}
	r := h.stt.Requests()[0]
	if r.BaseURL != "https://api.example.org/v1" || r.Key != "sk-secret-key" || r.Model != "whisper-1" || r.Language != "de" || r.Format.Ext != "webm" {
		t.Errorf("request %+v", r)
	}
	if log := h.lines.String(); strings.Contains(log, "Hello") || strings.Contains(log, "sk-") || !strings.Contains(log, "bytes=8") {
		t.Errorf("log %q", log)
	}
	h.stt.Err = errors.New("status 500")
	if _, err := h.service.Transcribe(h.member, webm, ""); !errors.Is(err, dictation.ErrUnavailable) {
		t.Errorf("a failing service: %v, want ErrUnavailable", err)
	}
	if _, err := h.service.Transcribe(h.member, webm, ""); !errors.Is(err, dictation.ErrTooMany) {
		t.Errorf("over the limit: %v, want ErrTooMany", err)
	}
	if _, err := h.service.Transcribe(h.admin, webm, ""); errors.Is(err, dictation.ErrTooMany) {
		t.Error("the limit is not per account")
	}
}

// What is no recording, too large or in an unknown language never leaves.
func TestABadRecordingNeverLeaves(t *testing.T) {
	h := newHarness(t, false)
	h.useService(t, "")
	for name, c := range map[string]struct {
		audio []byte
		lang  string
	}{
		"empty": {nil, ""}, "too large": {append(webm, make([]byte, dictation.MaxAudio)...), ""},
		"text": {[]byte("<html>hello</html>"), ""}, "language": {webm, "english"},
	} {
		if _, err := h.service.Transcribe(h.member, c.audio, c.lang); !errors.Is(err, dictation.ErrInvalidInput) {
			t.Errorf("%s: %v, want ErrInvalidInput", name, err)
		}
	}
	if len(h.stt.Requests()) != 0 {
		t.Error("the service was called")
	}
	for _, audio := range [][]byte{[]byte("OggS...."), []byte("....ftypM4A "), []byte("RIFF....WAVEfmt "), []byte("ID3...."), []byte("fLaC....")} {
		if _, err := h.service.Transcribe(h.admin, audio, ""); err != nil && !errors.Is(err, dictation.ErrTooMany) {
			t.Errorf("%q: %v", audio, err)
		}
	}
}

// The organization pays the service: a guest dictates in the browser only.
func TestAGuestSendsNoRecordingToTheService(t *testing.T) {
	h := newHarness(t, false)
	h.useService(t, "")
	guest := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleGuest})
	if _, err := h.service.Transcribe(guest, webm, "en"); !errors.Is(err, dictation.ErrForbidden) {
		t.Errorf("a guest: %v, want ErrForbidden", err)
	}
	if len(h.stt.Requests()) != 0 {
		t.Error("the service was called")
	}
}

// A demo instance sends no recording out: service cannot be chosen.
func TestADemoSendsNoRecordingOut(t *testing.T) {
	h := newHarness(t, true)
	_, err := h.service.Update(h.admin, dictation.Change{Mode: new(dictation.ModeService), BaseURL: new("https://x.example"), Model: new("m")})
	if !errors.Is(err, dictation.ErrForbidden) {
		t.Errorf("service on a demo: %v, want ErrForbidden", err)
	}
	if _, err := h.service.Update(h.admin, dictation.Change{Mode: new(dictation.ModeOff)}); err != nil {
		t.Errorf("off on a demo: %v", err)
	}
}
