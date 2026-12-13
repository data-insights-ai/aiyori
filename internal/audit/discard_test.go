// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package audit_test

import (
	"bytes"
	"log/slog"
	"testing"

	auditlog "github.com/bds421/rho-kit/observability/v2/auditlog"

	"github.com/data-insights-ai/aiyori/internal/audit"
)

// A demo instance keeps no audit log: no entry and no address is stored.
func TestADiscardingLogRecordsNothing(t *testing.T) {
	store := auditlog.NewMemoryStore()
	log := auditlog.New(store, auditlog.WithChainKey(bytes.Repeat([]byte{1}, 32)), auditlog.WithCursorKey(bytes.Repeat([]byte{2}, 32)))
	service, err := audit.NewService(log, audit.Settings{Discard: true}, requireAdmin, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	ctx := audit.WithRequest(t.Context(), audit.Request{IP: "203.0.113.7"})
	service.Record(ctx, audit.Entry{Action: audit.APIKeyCreated, Target: "api-keys/x"})
	page, err := service.List(asAdmin(t.Context()), audit.Filter{}, "", 10)
	if err != nil || len(page.Items) != 0 {
		t.Errorf("a discarding log holds %d entries, %v", len(page.Items), err)
	}
}
