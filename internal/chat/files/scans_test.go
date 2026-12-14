// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package files_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// scanner is a files.Scanner whose policy and verdict a test sets; it
// records the bytes it was sent.
type scanner struct {
	mu      sync.Mutex
	policy  files.ScanPolicy
	verdict files.Verdict
	err     error
	got     []string
}

func (s *scanner) ScanPolicy(context.Context) (files.ScanPolicy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.policy, nil
}

func (s *scanner) Scan(_ context.Context, f files.ScanFile) (files.Verdict, error) {
	body, err := io.ReadAll(f.Body)
	if err != nil {
		return files.Verdict{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.got = append(s.got, string(body))
	return s.verdict, s.err
}

func (s *scanner) set(fn func(*scanner)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(s)
}

func scanning(h *harness) *scanner {
	sc := &scanner{policy: files.ScanPolicy{On: true, MaxSize: 1 << 20}}
	h.service.SetScanner(sc)
	return sc
}

func (h *harness) upload(ctx context.Context, channelID uuid.UUID, name, content string) chat.Attachment {
	h.T.Helper()
	a, err := h.service.Upload(ctx, channelID, chat.Upload{Name: name, ContentType: "text/plain", Body: strings.NewReader(content)})
	if err != nil {
		h.T.Fatal(err)
	}
	return a
}

func (h *harness) drain() {
	h.T.Helper()
	if _, err := h.service.DrainScans(h.T.Context()); err != nil {
		h.T.Fatal(err)
	}
}

func (h *harness) attachment(id uuid.UUID) chat.Attachment {
	h.T.Helper()
	a, err := h.Store.AttachmentByID(h.T.Context(), id)
	if err != nil {
		h.T.Fatal(err)
	}
	return a
}

// Without a scanner an upload is ready at once and marked nothing, as
// before scanning existed.
func TestWithoutAScannerAnUploadIsReady(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	a := h.upload(ada, c.ID, "notes.txt", "hello")
	if a.State != chat.AttachmentReady || a.Scan != chat.ScanNone {
		t.Errorf("upload %+v", a)
	}
}

// An upload waits for the scanner and can go with a message at once; its
// readers download it once the scanner found it clean, and hear of it.
func TestACleanFileIsReleasedAfterTheScan(t *testing.T) {
	h := newHarness(t)
	sc := scanning(h)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	a := h.upload(ada, c.ID, "notes.txt", "hello")
	if a.State != chat.AttachmentScanning || a.Scan != chat.ScanPending {
		t.Fatalf("upload %+v", a)
	}
	m, err := h.Messages.Post(ada, c.ID, chat.NewMessage{Markdown: "see", AttachmentIDs: []uuid.UUID{a.ID}})
	if err != nil {
		t.Fatalf("a file waiting for the scanner goes with a message: %v", err)
	}
	bob, _ := h.Member()
	if _, _, err := h.service.Download(bob, a.ID); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("downloaded before the scan: %v", err)
	}
	h.Store.Events()
	h.drain()
	got := h.attachment(a.ID)
	if got.State != chat.AttachmentReady || got.Scan != chat.ScanClean || len(sc.got) != 1 || sc.got[0] != "hello" {
		t.Errorf("after the scan %+v, sent %v", got, sc.got)
	}
	if _, body, err := h.service.Download(bob, a.ID); err != nil || read(t, body) != "hello" {
		t.Errorf("download after the scan: %v", err)
	}
	events := h.Store.Events()
	if len(events) != 1 || events[0].Type != chat.AttachmentScanned || events[0].Topic != chat.ChannelTopic(c.ID) ||
		events[0].MessageID != m.ID || events[0].AttachmentID != a.ID {
		t.Errorf("events %+v", events)
	}
}

// A file the scanner found something in is blocked: never downloaded,
// never attached, its uploader told, the audit log names what was found.
func TestAnInfectedFileIsBlocked(t *testing.T) {
	h := newHarness(t)
	sc := scanning(h)
	sc.verdict = files.Verdict{Infected: true, Threat: "Eicar-Test-Signature\n\x00"}
	ada, adaID := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	a := h.upload(ada, c.ID, "eicar.com", "X5O!P%@AP")
	h.Store.Events()
	h.drain()
	got := h.attachment(a.ID)
	if got.State != chat.AttachmentBlocked || got.Scan != chat.ScanInfected || got.Threat != "Eicar-Test-Signature" {
		t.Errorf("after the scan %+v", got)
	}
	if _, _, err := h.service.Download(ada, a.ID); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a blocked file downloaded: %v", err)
	}
	if _, err := h.Messages.Post(ada, c.ID, chat.NewMessage{Markdown: "see", AttachmentIDs: []uuid.UUID{a.ID}}); !errors.Is(err, chat.ErrUploadUnavailable) {
		t.Errorf("a blocked file attached: %v", err)
	}
	events := h.Store.Events()
	if len(events) != 1 || events[0].Topic != chat.UserTopic(adaID) || events[0].AttachmentID != a.ID || events[0].ChannelID != c.ID {
		t.Errorf("events %+v", events)
	}
	notices := h.Store.Notices()
	if len(notices) != 1 {
		t.Fatalf("notices %+v", notices)
	}
	req, ok := notices[0].(notify.Request)
	if !ok || len(req.Recipients) != 1 || req.Recipients[0].UserID != adaID || req.Recipients[0].Source != files.SourceAttachmentBlocked ||
		req.Subject.ID != a.ID || req.Line["de"] == "" || req.Line["es"] == "" {
		t.Errorf("notice %+v", notices[0])
	}
	entry := h.Audit.Last(t)
	if entry.Action != audit.AttachmentBlocked || entry.Details["threat"] != "Eicar-Test-Signature" || entry.Target != "attachments/"+a.ID.String() {
		t.Errorf("audit %+v", entry)
	}
}

// A scanner that cannot check a file leaves it waiting and tries again
// later; held, it waits for good, released it goes out unscanned once the
// admin's time has passed.
func TestAnUnreachableScannerHoldsOrReleases(t *testing.T) {
	h := newHarness(t)
	sc := scanning(h)
	sc.err = errors.New("connection refused")
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	a := h.upload(ada, c.ID, "notes.txt", "hello")
	h.drain()
	if got := h.attachment(a.ID); got.State != chat.AttachmentScanning || got.Scan != chat.ScanPending || got.ScanAttempts != 1 {
		t.Errorf("after a failure %+v", got)
	}
	h.drain()
	if len(sc.got) != 1 {
		t.Errorf("retried before its wait: %d tries", len(sc.got))
	}
	h.Now = h.Now.Add(3 * time.Hour)
	h.drain()
	if got := h.attachment(a.ID); got.State != chat.AttachmentScanning || len(sc.got) != 2 {
		t.Errorf("held: %+v after %d tries", got, len(sc.got))
	}
	sc.set(func(s *scanner) { s.policy.ReleaseAfter = time.Hour })
	h.Now = h.Now.Add(time.Hour)
	h.drain()
	got := h.attachment(a.ID)
	if got.State != chat.AttachmentReady || got.Scan != chat.ScanUnavailable {
		t.Errorf("released: %+v", got)
	}
	if h.Audit.Last(t).Action != audit.AttachmentReleased {
		t.Errorf("audit %+v", h.Audit.Last(t))
	}
}

// A file larger than the scanner checks is stored unchecked and marked,
// or refused when the admin chose so; ciphertext is never scanned.
func TestWhatTheScannerCannotCheckIsMarked(t *testing.T) {
	h := newHarness(t)
	sc := scanning(h)
	sc.policy.MaxSize = 4
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	if a := h.upload(ada, c.ID, "big.txt", "hello"); a.State != chat.AttachmentReady || a.Scan != chat.ScanTooLarge {
		t.Errorf("too large, stored: %+v", a)
	}
	sc.set(func(s *scanner) { s.policy.RefuseLarger = true })
	_, err := h.service.Upload(ada, c.ID, chat.Upload{Name: "big.txt", ContentType: "text/plain", Body: strings.NewReader("hello")})
	if !errors.Is(err, chat.ErrTooLarge) || !strings.Contains(err.Error(), "malware scanner") {
		t.Errorf("too large, refused: %v", err)
	}
	if a := h.upload(ada, c.ID, "ok.txt", "hi"); a.Scan != chat.ScanPending {
		t.Errorf("within the size: %+v", a)
	}
	if len(sc.got) != 0 {
		t.Errorf("sent at upload: %v", sc.got)
	}
}

// Turning scanning off releases what still waits, marked unscanned.
func TestTurningScanningOffReleasesWhatWaits(t *testing.T) {
	h := newHarness(t)
	sc := scanning(h)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	a := h.upload(ada, c.ID, "notes.txt", "hello")
	sc.set(func(s *scanner) { s.policy = files.ScanPolicy{} })
	h.drain()
	if got := h.attachment(a.ID); got.State != chat.AttachmentReady || got.Scan != chat.ScanUnavailable || len(sc.got) != 0 {
		t.Errorf("released: %+v, sent %v", got, sc.got)
	}
}

// The scanner's name for a threat is kept as one printable line of at
// most chat.MaxThreat characters.
func TestAThreatIsOnePrintableLine(t *testing.T) {
	for in, want := range map[string]string{
		"  Win.Test.EICAR_HDB-1 ": "Win.Test.EICAR_HDB-1",
		"a\r\nb c\x1bd":           "abcd",
		strings.Repeat("x", 300):  strings.Repeat("x", chat.MaxThreat),
	} {
		if got := files.Threat(in); got != want {
			t.Errorf("Threat(%q) = %q, want %q", in, got, want)
		}
	}
}
