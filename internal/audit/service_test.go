// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package audit_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"
	"uuid"

	kitauditlog "github.com/bds421/rho-kit/observability/v2/auditlog"

	"github.com/data-insights-ai/aiyori/internal/audit"
)

var errNotAdmin = errors.New("not an admin")

type adminKey struct{}

func asAdmin(ctx context.Context) context.Context { return context.WithValue(ctx, adminKey{}, true) }

func requireAdmin(ctx context.Context) error {
	if ctx.Value(adminKey{}) == nil {
		return errNotAdmin
	}
	return nil
}

type harness struct {
	service *audit.Service
	store   *kitauditlog.MemoryStore
	log     *kitauditlog.Logger
	now     time.Time
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{store: kitauditlog.NewMemoryStore(), now: time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)}
	h.log = kitauditlog.New(h.store, kitauditlog.WithChainKey(bytes.Repeat([]byte{1}, 32)), kitauditlog.WithCursorKey(bytes.Repeat([]byte{2}, 32)))
	service, err := audit.NewService(h.log, audit.Settings{Now: func() time.Time { return h.now }}, requireAdmin, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	h.service = service
	return h
}

func TestAnEntryCarriesItsRequestAndReadsBack(t *testing.T) {
	h := newHarness(t)
	actor, key := uuid.NewV7(), uuid.NewV7()
	ctx := audit.WithRequest(t.Context(), audit.Request{ID: "req-1", IP: "203.0.113.7"})
	h.service.Record(ctx, audit.Entry{
		Action: audit.APIKeyCreated, Target: "api-keys/x", Actor: actor, KeyID: key, Details: map[string]string{"scopes": "chat:read"},
	})
	page, err := h.service.List(asAdmin(t.Context()), audit.Filter{}, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("%d entries", len(page.Items))
	}
	e := page.Items[0]
	if e.Actor != actor || e.KeyID != key || e.Action != audit.APIKeyCreated || e.Outcome != audit.OutcomeSuccess ||
		e.IP != "203.0.113.7" || e.RequestID != "req-1" || e.Details["scopes"] != "chat:read" || !e.At.Equal(h.now) {
		t.Errorf("read back %+v", e)
	}
	if err := h.log.VerifyChain(t.Context()); err != nil {
		t.Errorf("chain: %v", err)
	}
}

func TestAFailedSignInHasNoActorAndABadAddressIsLeftOut(t *testing.T) {
	h := newHarness(t)
	ctx := audit.WithRequest(t.Context(), audit.Request{IP: "not an address"})
	h.service.Record(ctx, audit.Entry{Action: audit.SessionSignInFailed, Target: "sessions", Outcome: audit.OutcomeFailure})
	page, _ := h.service.List(asAdmin(t.Context()), audit.Filter{}, "", 10)
	if len(page.Items) != 1 || page.Items[0].Actor != (uuid.UUID{}) || page.Items[0].IP != "" || page.Items[0].Outcome != audit.OutcomeFailure {
		t.Errorf("read back %+v", page.Items)
	}
}

func TestOnlyAdminsReadTheLog(t *testing.T) {
	h := newHarness(t)
	if _, err := h.service.List(t.Context(), audit.Filter{}, "", 10); !errors.Is(err, errNotAdmin) {
		t.Errorf("list as a member: %v", err)
	}
	if _, err := h.service.Export(t.Context(), audit.Filter{}); !errors.Is(err, errNotAdmin) {
		t.Errorf("export as a member: %v", err)
	}
}

func TestFiltersAndPagesNarrowTheLog(t *testing.T) {
	h := newHarness(t)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	for i := range 5 {
		h.now = h.now.Add(time.Minute)
		actor := ada
		if i%2 == 1 {
			actor = bob
		}
		h.service.Record(t.Context(), audit.Entry{Action: audit.MemberAdded, Target: "channels/c", Actor: actor})
	}
	h.service.Record(t.Context(), audit.Entry{Action: audit.UserDisabled, Target: "users/u", Actor: ada})
	ctx := asAdmin(t.Context())
	if page, _ := h.service.List(ctx, audit.Filter{Actor: bob}, "", 10); len(page.Items) != 2 {
		t.Errorf("bob's entries: %d", len(page.Items))
	}
	if page, _ := h.service.List(ctx, audit.Filter{Action: audit.UserDisabled}, "", 10); len(page.Items) != 1 {
		t.Errorf("disables: %d", len(page.Items))
	}
	start := time.Date(2026, 11, 27, 9, 2, 0, 0, time.UTC)
	if page, _ := h.service.List(ctx, audit.Filter{Since: start, Until: start.Add(2 * time.Minute)}, "", 10); len(page.Items) != 3 {
		t.Errorf("entries from 9:02 to 9:04: %d", len(page.Items))
	}
	first, _ := h.service.List(ctx, audit.Filter{}, "", 4)
	second, err := h.service.List(ctx, audit.Filter{}, first.Next, 4)
	if err != nil || len(first.Items) != 4 || len(second.Items) != 2 || second.Next != "" {
		t.Errorf("pages of %d and %d (next %q): %v", len(first.Items), len(second.Items), second.Next, err)
	}
	if _, err := h.service.List(ctx, audit.Filter{}, "forged", 4); !errors.Is(err, audit.ErrInvalidInput) {
		t.Errorf("a forged cursor: %v", err)
	}
	if _, err := h.service.List(ctx, audit.Filter{Since: start, Until: start.Add(-time.Second)}, "", 4); !errors.Is(err, audit.ErrInvalidInput) {
		t.Errorf("a time range that ends before it starts: %v", err)
	}
	events, err := h.service.Export(ctx, audit.Filter{Action: audit.MemberAdded})
	if err != nil {
		t.Fatal(err)
	}
	exported := 0
	for _, err := range events {
		if err != nil {
			t.Fatal(err)
		}
		exported++
	}
	if exported != 5 {
		t.Errorf("exported %d, want 5", exported)
	}
}

func TestRetentionHasAFloor(t *testing.T) {
	log := kitauditlog.New(kitauditlog.NewMemoryStore(),
		kitauditlog.WithChainKey(bytes.Repeat([]byte{1}, 32)), kitauditlog.WithCursorKey(bytes.Repeat([]byte{2}, 32)))
	if _, err := audit.NewService(log, audit.Settings{Retention: 24 * time.Hour}, requireAdmin, slog.New(slog.DiscardHandler)); err == nil {
		t.Error("a day of retention was accepted")
	}
	s, err := audit.NewService(log, audit.Settings{}, requireAdmin, slog.New(slog.DiscardHandler))
	if err != nil || s.Retention() != audit.DefaultRetention {
		t.Errorf("default retention %v: %v", s.Retention(), err)
	}
}

// A person's export reads every entry that names them, as actor or in the
// target, without an admin caller; entries about others stay out.
func TestAboutFindsTheEntriesThatNameAnAccount(t *testing.T) {
	h := newHarness(t)
	person, other := uuid.NewV7(), uuid.NewV7()
	ctx := t.Context()
	h.service.Record(ctx, audit.Entry{Action: audit.SessionSignedIn, Target: "sessions/s", Actor: person})
	h.service.Record(ctx, audit.Entry{Action: audit.UserDisabled, Target: "users/" + person.String(), Actor: other})
	h.service.Record(ctx, audit.Entry{Action: audit.UserEnabled, Target: "users/" + other.String(), Actor: other})
	events, err := h.service.About(ctx, person)
	if err != nil {
		t.Fatal(err)
	}
	var actions []audit.Action
	for e, err := range events {
		if err != nil {
			t.Fatal(err)
		}
		actions = append(actions, e.Action)
	}
	if len(actions) != 2 || actions[0] != audit.UserDisabled || actions[1] != audit.SessionSignedIn {
		t.Errorf("about the person: %v, want the disabling and the sign-in, newest first", actions)
	}
}
