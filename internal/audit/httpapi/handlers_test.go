// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	kitauditlog "github.com/bds421/rho-kit/observability/v2/auditlog"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/audit"
)

func testHandlers(t *testing.T) (*Handlers, *audit.Service) {
	t.Helper()
	log := kitauditlog.New(kitauditlog.NewMemoryStore(),
		kitauditlog.WithChainKey(bytes.Repeat([]byte{1}, 32)), kitauditlog.WithCursorKey(bytes.Repeat([]byte{2}, 32)))
	service, err := audit.NewService(log, audit.Settings{}, func(context.Context) error { return nil }, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return NewHandlers(service), service
}

func exported(t *testing.T, h *Handlers, format api.ExportAuditEventsParamsFormat) *httptest.ResponseRecorder {
	t.Helper()
	res, err := h.ExportAuditEvents(t.Context(), api.ExportAuditEventsRequestObject{Params: api.ExportAuditEventsParams{Format: &format}})
	apitest.Answer(t, res)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	if err := res.VisitExportAuditEventsResponse(rec); err != nil {
		t.Fatal(err)
	}
	return rec
}

func TestTheJSONExportIsAnArrayOfEvents(t *testing.T) {
	h, service := testHandlers(t)
	if body := exported(t, h, "json").Body.String(); body != "[]" {
		t.Errorf("an empty log exports %q", body)
	}
	for range 3 {
		service.Record(t.Context(), audit.Entry{Action: audit.UserDisabled, Target: "users/x"})
	}
	rec := exported(t, h, "json")
	var events []api.AuditEvent
	if err := json.Unmarshal(rec.Body.Bytes(), &events); err != nil || len(events) != 3 {
		t.Errorf("%d events: %v", len(events), err)
	}
	if rec.Header().Get("Content-Type") != "application/json" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("headers %v", rec.Header())
	}
}

func TestTheCSVExportKeepsSpreadsheetsFromRunningFormulas(t *testing.T) {
	h, service := testHandlers(t)
	service.Record(t.Context(), audit.Entry{Action: audit.ChannelUpdated, Target: "=HYPERLINK(\"x\")"})
	body := exported(t, h, "csv").Body.String()
	lines := strings.Split(strings.TrimSpace(body), "\n")
	if len(lines) != 2 || lines[0] != strings.Join(csvHeader, ",") {
		t.Fatalf("csv %q", body)
	}
	if !strings.Contains(lines[1], `"'=HYPERLINK(""x"")"`) {
		t.Errorf("a formula target is written as %q", lines[1])
	}
}

// A CSV export that stops early says so in its last row, since its status
// line went out already.
func TestACSVExportThatStopsEarlyEndsWithTheTruncatedRow(t *testing.T) {
	failed := errors.New("read failed")
	events := func(yield func(audit.Event, error) bool) {
		if yield(audit.Event{ID: "1", Action: audit.InviteCreated}, nil) {
			yield(audit.Event{}, failed)
		}
	}
	var out strings.Builder
	if err := writeCSV(&out, events); !errors.Is(err, failed) {
		t.Fatalf("error %v, want the read's", err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 || lines[2] != csvTruncated {
		t.Errorf("export %q, want the header, one row and %q", out.String(), csvTruncated)
	}
}
