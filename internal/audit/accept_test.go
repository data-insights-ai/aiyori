// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package audit_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
)

// acceptOne chains h as the api does for the work role and reads it back.
func acceptOne(t *testing.T, h *harness, handed audit.Handed) audit.Event {
	t.Helper()
	if err := h.service.Accept(t.Context(), uuid.NewV7().String(), handed); err != nil {
		t.Fatal(err)
	}
	page, err := h.service.List(asAdmin(t.Context()), audit.Filter{}, "", 10)
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("read back %+v: %v", page.Items, err)
	}
	return page.Items[0]
}

// A taken-over work role cannot backdate an entry before a hold, a
// deletion or a cut: the api seals its own time and keeps the stated one
// only as a detail.
func TestAHandedOverEntryIsSealedAtTheAPIsTime(t *testing.T) {
	h := newHarness(t)
	stated := h.now.Add(-30 * 24 * time.Hour)
	e := acceptOne(t, h, audit.Handed{At: stated, Entry: audit.Entry{Action: audit.AssistantAnswered, Target: "messages/1"}})
	if !e.At.Equal(h.now) || e.Details[audit.HandedAt] != stated.Format(time.RFC3339Nano) || e.Details[audit.HandedBy] != "work" {
		t.Errorf("at %v, details %v; want the api's time %v and the stated one as a detail", e.At, e.Details, h.now)
	}
}

// The work role serves no request, so an API key it names is its claim on
// someone else's key: the api chains the entry without it.
func TestAHandedOverEntryNamesNoAPIKey(t *testing.T) {
	h := newHarness(t)
	e := acceptOne(t, h, audit.Handed{At: h.now, Entry: audit.Entry{Action: audit.ConnectorSkillsImported, Target: "connectors/1", KeyID: uuid.NewV7()}})
	if e.KeyID != (uuid.UUID{}) || e.RequestID != "" {
		t.Errorf("key %v, request %q; want neither", e.KeyID, e.RequestID)
	}
}
