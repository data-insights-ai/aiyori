// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scanning_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/scanning"
	"github.com/data-insights-ai/aiyori/internal/modules/scanning/scanningtest"
)

type harness struct {
	service *scanning.Service
	store   *scanningtest.Store
	scanner *scanningtest.Scanner
	log     *audittest.Recorder
	lines   *bytes.Buffer
	on      *bool
	member  context.Context
	admin   context.Context
}

func newHarness(t *testing.T, demo bool) harness {
	t.Helper()
	on := true
	h := harness{store: &scanningtest.Store{}, scanner: &scanningtest.Scanner{}, log: &audittest.Recorder{}, lines: &bytes.Buffer{}, on: &on}
	h.service = scanning.NewService(scanning.Ports{
		Store: h.store, Scanner: h.scanner, Audit: h.log, Logger: slog.New(slog.NewTextHandler(h.lines, nil)),
		On: func() bool { return *h.on }, Demo: demo, Progress: waitingFiles(42),
	})
	h.member = identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleMember})
	h.admin = identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin})
	return h
}

// waitingFiles is how many stored files wait for their first check.
type waitingFiles int

func (w waitingFiles) BackfillWaiting(context.Context) (int, error) { return int(w), nil }

const scannerURL = "icap://scanner.internal:1344/srv_clamav"

func (h harness) useICAP(t *testing.T, ch scanning.Change) {
	t.Helper()
	ch.Mode, ch.URL = new(scanning.ModeICAP), new(scannerURL)
	if _, err := h.service.Update(h.admin, ch); err != nil {
		t.Fatal(err)
	}
}

func file(content string) files.ScanFile {
	return files.ScanFile{ID: uuid.NewV7(), Name: "secret-plan.pdf", ContentType: "application/pdf", Size: int64(len(content)), Body: strings.NewReader(content)}
}

// A new workspace scans nothing, and says so to everyone.
func TestANewWorkspaceScansNothing(t *testing.T) {
	h := newHarness(t, false)
	s, err := h.service.Settings(h.member)
	if err != nil || s.Mode != scanning.ModeOff || s.MaxSize != scanning.DefaultMaxSize || s.OverLimit != scanning.OverLimitStore || s.Full {
		t.Errorf("settings %+v, %v", s, err)
	}
	policy, err := h.service.ScanPolicy(t.Context())
	if err != nil || policy.On {
		t.Errorf("policy %+v, %v", policy, err)
	}
}

// Everyone reads where files go and which are checked; only an admin the
// address and what happens while the scanner is down.
func TestAMemberReadsTheHostAndAnAdminEverything(t *testing.T) {
	h := newHarness(t, false)
	h.useICAP(t, scanning.Change{Unreachable: new(scanning.UnreachableRelease), ReleaseAfter: new(2 * time.Hour)})
	s, err := h.service.Settings(h.member)
	if err != nil || s.Host != "scanner.internal" || s.URL != "" || s.Full || s.Unreachable != "" {
		t.Errorf("member %+v, %v", s, err)
	}
	s, err = h.service.Settings(h.admin)
	if err != nil || !s.Full || s.URL != scannerURL || s.Unreachable != scanning.UnreachableRelease || s.ReleaseAfter != 2*time.Hour ||
		s.BackfillWaiting != 42 || s.BackfillPerMinute != scanning.DefaultBackfillPerMinute {
		t.Errorf("admin %+v, %v", s, err)
	}
	if got := h.log.Last(t); got.Action != audit.ScanningSettingsUpdated || got.Details["mode"] != "icap" ||
		got.Details["fields"] != "url,unreachable,releaseAfterMinutes,mode" {
		t.Errorf("audit %+v", got)
	}
	if h.store.Changes() != 1 {
		t.Errorf("changes %d", h.store.Changes())
	}
}

// Only an admin changes the settings, and only to what holds.
func TestAChangeIsAnAdminsAndChecked(t *testing.T) {
	h := newHarness(t, false)
	if _, err := h.service.Update(h.member, scanning.Change{Mode: new(scanning.ModeOff)}); !errors.Is(err, scanning.ErrForbidden) {
		t.Errorf("member: %v", err)
	}
	for name, ch := range map[string]scanning.Change{
		"icap without a url":   {Mode: new(scanning.ModeICAP)},
		"http":                 {URL: new("https://scanner.example.com/scan")},
		"no service":           {URL: new("icap://scanner.internal:1344")},
		"a user":               {URL: new("icap://u:p@scanner.internal/avscan")},
		"a query":              {URL: new("icap://scanner.internal/avscan?x=1")},
		"a port out of range":  {URL: new("icap://scanner.internal:70000/avscan")},
		"a size too small":     {MaxSize: new(int64(1000))},
		"a size too large":     {MaxSize: new(int64(2 << 30))},
		"an unknown overLimit": {OverLimit: new(scanning.OverLimit("warn"))},
		"an unknown mode":      {Mode: new(scanning.Mode("clamav"))},
		"a release too soon":   {ReleaseAfter: new(time.Minute)},
		"an unknown fallback":  {Unreachable: new(scanning.Unreachable("ask"))},
	} {
		if _, err := h.service.Update(h.admin, ch); !errors.Is(err, scanning.ErrInvalidInput) {
			t.Errorf("%s: %v, want ErrInvalidInput", name, err)
		}
	}
	if h.store.Changes() != 0 {
		t.Errorf("a refused change was stored: %d", h.store.Changes())
	}
}

// A demo instance sends no file out.
func TestADemoInstanceRefusesAScanner(t *testing.T) {
	h := newHarness(t, true)
	_, err := h.service.Update(h.admin, scanning.Change{Mode: new(scanning.ModeICAP), URL: new(scannerURL)})
	if !errors.Is(err, scanning.ErrForbidden) {
		t.Errorf("demo: %v", err)
	}
}

// The policy chat's files apply follows the admin's choices.
func TestThePolicyFollowsTheSettings(t *testing.T) {
	h := newHarness(t, false)
	h.useICAP(t, scanning.Change{MaxSize: new(int64(10 << 20)), OverLimit: new(scanning.OverLimitRefuse)})
	policy, err := h.service.ScanPolicy(t.Context())
	if err != nil || policy != (files.ScanPolicy{On: true, MaxSize: 10 << 20, RefuseLarger: true}) {
		t.Errorf("hold: %+v, %v", policy, err)
	}
	if _, err := h.service.Update(h.admin, scanning.Change{BackfillPerMinute: new(0)}); !errors.Is(err, scanning.ErrInvalidInput) {
		t.Errorf("a pace of none: %v", err)
	}

	if _, err := h.service.Update(h.admin, scanning.Change{Unreachable: new(scanning.UnreachableRelease)}); err != nil {
		t.Fatal(err)
	}
	policy, err = h.service.ScanPolicy(t.Context())
	if err != nil || policy.ReleaseAfter != scanning.DefaultReleaseAfter {
		t.Errorf("release: %+v, %v", policy, err)
	}
}

// A scan goes to the scanner of the settings and logs no file name; a
// switched-off module sends nothing, and the file waits.
func TestAScanGoesToTheScannerUnlessSwitchedOff(t *testing.T) {
	h := newHarness(t, false)
	if _, err := h.service.Scan(t.Context(), file("x")); !errors.Is(err, scanning.ErrUnavailable) {
		t.Errorf("while off: %v", err)
	}
	h.useICAP(t, scanning.Change{})
	h.scanner.Verdict = files.Verdict{Infected: true, Threat: "Eicar-Test-Signature"}
	v, err := h.service.Scan(t.Context(), file("X5O!P%@AP"))
	if err != nil || v != h.scanner.Verdict {
		t.Errorf("verdict %+v, %v", v, err)
	}
	urls, bodies := h.scanner.Scanned()
	if len(urls) != 1 || urls[0] != scannerURL || bodies[0] != "X5O!P%@AP" {
		t.Errorf("scanned %v %v", urls, bodies)
	}
	if strings.Contains(h.lines.String(), "secret-plan") {
		t.Errorf("the log names the file: %s", h.lines)
	}
	*h.on = false
	if _, err := h.service.Scan(t.Context(), file("x")); !errors.Is(err, scanning.ErrUnavailable) {
		t.Errorf("switched off: %v", err)
	}
	if urls, _ := h.scanner.Scanned(); len(urls) != 1 {
		t.Errorf("switched off, a file went out: %v", urls)
	}
	if policy, err := h.service.ScanPolicy(t.Context()); err != nil || !policy.On {
		t.Errorf("switched off, the policy let files through: %+v, %v", policy, err)
	}
	h.scanner.Err, *h.on = errors.New("connection refused"), true
	if _, err := h.service.Scan(t.Context(), file("x")); !errors.Is(err, scanning.ErrUnavailable) {
		t.Errorf("a failing scanner: %v", err)
	}
}

// Stored files go to the scanner at the admin's pace, by the clock, and
// none while scanning is off.
func TestStoredFilesGoAtTheAdminsPace(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	service := scanning.NewService(scanning.Ports{Store: &scanningtest.Store{}, Scanner: &scanningtest.Scanner{}, Now: func() time.Time { return now }})
	admin := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin})
	paced := func() int {
		n := 0
		for {
			ok, err := service.Pace(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if !ok {
				return n
			}
			n++
		}
	}
	if n := paced(); n != 0 {
		t.Errorf("while off: %d", n)
	}
	if _, err := service.Update(admin, scanning.Change{Mode: new(scanning.ModeICAP), URL: new(scannerURL), BackfillPerMinute: new(2)}); err != nil {
		t.Fatal(err)
	}
	if n := paced(); n != 2 {
		t.Errorf("at 2 a minute, at once: %d", n)
	}
	now = now.Add(30 * time.Second)
	if n := paced(); n != 1 {
		t.Errorf("half a minute later: %d", n)
	}
}
