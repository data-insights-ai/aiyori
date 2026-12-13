// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package auditing

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	kitauditlog "github.com/bds421/rho-kit/observability/v2/auditlog"

	"github.com/data-insights-ai/aiyori/internal/audit"
)

func record(t *testing.T, log *kitauditlog.Logger, n int) {
	t.Helper()
	recordAt(t, log, n, time.Time{})
}

// recordAt appends n entries written at at (now for zero).
func recordAt(t *testing.T, log *kitauditlog.Logger, n int, at time.Time) {
	t.Helper()
	for range n {
		event := kitauditlog.Event{Timestamp: at, Actor: "a", Action: "invite.created", Resource: "invites/x", Status: kitauditlog.StatusSuccess}
		err := log.LogE(context.Background(), event)
		if err != nil {
			t.Fatal(err)
		}
	}
}

var testRetentionKey = bytes.Repeat([]byte{8}, 32)

// memoryCheck is the chain check serve's commands run, on a memory store,
// with no kept cut, no cut key and every entry by a known writer.
func memoryCheck(store *kitauditlog.MemoryStore, log *kitauditlog.Logger) chainCheck {
	return chainCheck{
		log: log, records: store, checks: &memoryAudit{},
		RetentionKey: testRetentionKey, Retention: audit.DefaultRetention, now: time.Now,
	}
}

// memoryAudit is auditChecks and cutKeeper in memory.
type memoryAudit struct {
	cuts    []string
	uncut   [][]byte
	unknown int64
}

func (m *memoryAudit) Keep(_ context.Context, cut string) error {
	m.cuts = append([]string{cut}, m.cuts...)
	return nil
}

func (m *memoryAudit) Cuts(context.Context) ([]string, error)        { return m.cuts, nil }
func (m *memoryAudit) UnknownWriters(context.Context) (int64, error) { return m.unknown, nil }
func (m *memoryAudit) Uncut(context.Context) ([][]byte, error)       { return m.uncut, nil }

// An entry no login that may write one wrote fails the verification.
func TestAuditVerifyFailsOnAnEntryOfAnUnknownWriter(t *testing.T) {
	t.Parallel()
	store := kitauditlog.NewMemoryStore()
	log := kitauditlog.New(store, kitauditlog.WithChainKey(bytes.Repeat([]byte{5}, 32)), kitauditlog.WithCursorKey(bytes.Repeat([]byte{7}, 32)))
	record(t, log, 1)
	check := memoryCheck(store, log)
	check.checks = &memoryAudit{unknown: 1}
	if err := verifyChain(t.Context(), check, "", &strings.Builder{}); err == nil {
		t.Error("an entry of an unknown writer verified")
	}
}

// audit-verify prints a head that verifies the next run as its anchor,
// across a rotation to a new chain key that keeps the old one listed.
func TestAuditVerifyKeepsItsAnchorAcrossAKeyRotation(t *testing.T) {
	t.Parallel()
	store := kitauditlog.NewMemoryStore()
	first, second := ChainKey(bytes.Repeat([]byte{5}, 32)), ChainKey(bytes.Repeat([]byte{6}, 32))
	cursor := kitauditlog.WithCursorKey(bytes.Repeat([]byte{7}, 32))
	before := kitauditlog.New(store, kitauditlog.WithChainKeys(first), cursor)
	record(t, before, 2)
	var anchor strings.Builder
	if err := verifyChain(t.Context(), memoryCheck(store, before), "", &anchor); err != nil {
		t.Fatal(err)
	}

	after := kitauditlog.New(store, kitauditlog.WithChainKeys(second, first), cursor)
	if err := after.RecordRotation(t.Context()); err != nil {
		t.Fatal(err)
	}
	record(t, after, 1)
	var head strings.Builder
	if err := verifyChain(t.Context(), memoryCheck(store, after), strings.TrimSpace(anchor.String()), &head); err != nil {
		t.Fatalf("with the anchor %q: %v", anchor.String(), err)
	}
	if !strings.HasPrefix(head.String(), "5:"+second.ID+":") {
		t.Errorf("head %q, want 5 entries sealed by %s", head.String(), second.ID)
	}

	// Without the old key the entries it sealed do not verify.
	forgot := kitauditlog.New(store, kitauditlog.WithChainKeys(second), cursor)
	if err := verifyChain(t.Context(), memoryCheck(store, forgot), "", &strings.Builder{}); err == nil {
		t.Error("a chain verified without the key of its oldest entries")
	}
	if err := verifyChain(t.Context(), memoryCheck(store, after), "not-a-head", &strings.Builder{}); err == nil {
		t.Error("a malformed anchor was accepted")
	}
}
