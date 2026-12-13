// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"encoding/json/v2"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bds421/rho-kit/httpx/v2/middleware/stack"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/app/limits"
	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/realtime"
)

// An action through the API reaches the audit log with its key, request
// and address, and an admin's unlimited key reads it back through the API.
func TestTheAuditLogRecordsTheRequestOfAnAction(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	path := "/channels/" + w.allowed.String() + "/members"
	if rec := w.call(t, http.MethodPost, path, `{"userId":"`+w.bob.String()+`"}`); rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
		t.Fatalf("add member: %d %s", rec.Code, rec.Body)
	}
	rec := w.callWith(t, w.adminToken, http.MethodGet, "/audit-events?action=channel.member_added", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	var list api.AuditEventList
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 || list.RetentionDays != 365 {
		t.Fatalf("entries %+v, retention %d", list.Items, list.RetentionDays)
	}
	e := list.Items[0]
	if e.KeyId == nil || e.Ip == nil || *e.Ip != "192.0.2.1" || e.RequestId == nil || *e.RequestId == "" ||
		!strings.HasSuffix(e.Target, "/members/"+w.bob.String()) {
		t.Errorf("entry %+v", e)
	}
	csv := w.callWith(t, w.adminToken, http.MethodGet, "/audit-events/export?format=csv&action=channel.member_added", "")
	if csv.Code != http.StatusOK || !strings.HasPrefix(csv.Header().Get("Content-Type"), "text/csv") ||
		!strings.Contains(csv.Header().Get("Content-Disposition"), "attachment") || strings.Count(csv.Body.String(), "\n") != 2 {
		t.Errorf("csv export: %d %q %s", csv.Code, csv.Header(), csv.Body)
	}
}

// An export well over rho-kit's 1 MiB response buffer streams through the
// whole stack, as serve builds it, instead of failing in the buffering
// timeout.
func TestALargeAuditExportStreamsThroughTheStack(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	ctx := audit.WithRequest(t.Context(), audit.Request{ID: "req", IP: "192.0.2.1"})
	padding := strings.Repeat("x", 4<<10)
	const entries = 400 // 400 × 4 KiB ≈ 1.6 MiB
	for range entries {
		w.app.audits.Record(ctx, audit.Entry{Action: audit.InviteCreated, Target: "invites/x", Details: map[string]string{"pad": padding}})
	}
	server := httptest.NewServer(stack.Default(w.app.handler, slog.New(slog.DiscardHandler), limits.StackOptions(testLimits(time.Second), realtime.Path)...))
	t.Cleanup(server.Close)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+"/api/v1/audit-events/export?format=json&action=invite.created", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+w.adminToken)
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close() //nolint:errcheck // read-only
	var events []api.AuditEvent
	if err := json.UnmarshalRead(res.Body, &events); err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("export: %d, %v", res.StatusCode, err)
	}
	if len(events) != entries {
		t.Errorf("exported %d entries, want %d", len(events), entries)
	}
}
