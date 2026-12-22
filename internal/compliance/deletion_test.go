// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compliance_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/compliance"
	"github.com/data-insights-ai/aiyori/internal/compliance/compliancetest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/waysin"
)

// A deletion records what each part reads first, erases identity, then
// the parts that act in the person's name, chat, notify and the other
// parts, each with what it kept, and is in the audit log; one that stops
// half way is finished by the next sweep from what was recorded; a
// refused one erases nothing.
func TestDeletingAnAccountAndFinishingItLater(t *testing.T) {
	h := newHarness(t, nil)
	ctx := as(identity.RoleMember)
	h.modules.Fail = map[string]error{"notifications": errors.New("database down")}
	if _, err := h.service.DeleteMyAccount(ctx); err == nil {
		t.Fatal("a failed step went unnoticed")
	}
	if pending, _ := h.store.PendingErasures(ctx); len(pending) != 1 || string(pending[0].Kept["data"]) != `["kept"]` {
		t.Fatalf("pending %+v, want the deletion kept with what the parts read", pending)
	}
	h.modules.Fail, h.data.Kept = nil, []byte(`["changed"]`)
	if _, err := h.service.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if pending, _ := h.store.PendingErasures(ctx); len(pending) != 0 {
		t.Errorf("pending %v after the sweep", pending)
	}
	want := []string{"identity", "acting", "chat", "notifications", "identity", "acting", "chat", "notifications", "data"}
	if !slices.Equal(h.modules.Calls, want) {
		t.Errorf("calls %v, want %v", h.modules.Calls, want)
	}
	if len(h.data.Erased) != 1 || string(h.data.Erased[0]) != `["kept"]` {
		t.Errorf("the data part erased with %q, want what it read when the deletion began", h.data.Erased)
	}
	if len(h.modules.Entries) != 1 || h.modules.Entries[0].Action != audit.UserDeleted {
		t.Errorf("audit %+v", h.modules.Entries)
	}

	h.modules.Calls, h.modules.Refuse = nil, identity.ErrForbidden
	if _, err := h.service.DeleteAccount(ctx, uuid.NewV7()); !errors.Is(err, identity.ErrForbidden) || len(h.modules.Calls) != 0 {
		t.Errorf("a refused deletion: %v, calls %v", err, h.modules.Calls)
	}
	h.modules.Calls, h.data.Erased = nil, nil
	ctx = as(identity.RoleAdmin) // another person, whose account still is
	h.modules.Refuse, h.modules.Fail = nil, map[string]error{"identity": identity.ErrInvalidInput}
	if _, err := h.service.DeleteMyAccount(ctx); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("the last admin: %v", err)
	}
	if len(h.data.Erased) != 0 || !slices.Equal(h.modules.Calls, []string{"identity"}) {
		t.Errorf("a refused account deletion erased the parts (calls %v)", h.modules.Calls)
	}
	if pending, _ := h.store.PendingErasures(ctx); len(pending) != 0 {
		t.Errorf("a refused erasure stays pending: %v", pending)
	}
}

// A deletion identity refuses is over with its answer: it leaves no record
// a later sweep would carry out, whatever the refusal says.
func TestARefusedDeletionLeavesNothingPending(t *testing.T) {
	for _, refusal := range []error{identity.ErrInvalidInput, identity.ErrConflict, waysin.ErrNoEmergencyAccess, identity.ErrForbidden, identity.ErrNotFound} {
		h := newHarness(t, nil)
		h.modules.Fail = map[string]error{"identity": refusal}
		_, err := h.service.DeleteAccount(as(identity.RoleAdmin), uuid.NewV7())
		if !errors.Is(err, refusal) {
			t.Errorf("refused with %v: %v", refusal, err)
		}
		pending, _ := h.store.PendingErasures(t.Context())
		if len(pending) != 0 || len(h.modules.Entries) != 0 {
			t.Errorf("refused with %v: pending %v, audit %+v", refusal, pending, h.modules.Entries)
		}
	}
}

// The sweep never ends an account: a recorded deletion whose account still
// is was refused (by a release that kept its record) or failed before it
// began, so the sweep drops it once no request can be at it, and names it
// in the log.
func TestTheSweepDropsADeletionThatEndedNothing(t *testing.T) {
	h := newHarness(t, nil)
	var log bytes.Buffer
	deps := h.modules.Deps(h.store, h.acting, h.data)
	service := compliance.NewService(deps, compliance.Fixed{}, compliance.WithClock(func() time.Time { return h.now }),
		compliance.WithLogger(slog.New(slog.NewTextHandler(&log, nil))))
	person := uuid.NewV7()
	err := h.store.AddErasure(t.Context(), compliance.Erasure{UserID: person}, h.now.Add(-59*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	for _, left := range []int{1, 0} {
		if _, err := service.Sweep(t.Context()); err != nil {
			t.Fatal(err)
		}
		pending, _ := h.store.PendingErasures(t.Context())
		if len(pending) != left || len(h.modules.Calls) != 0 {
			t.Fatalf("pending %v (want %d), calls %v (want none)", pending, left, h.modules.Calls)
		}
		h.now = h.now.Add(time.Minute)
	}
	if !strings.Contains(log.String(), person.String()) {
		t.Errorf("the log %q does not name the dropped deletion", log.String())
	}

	// While identity cannot say whether the account ended, nothing is dropped.
	err = h.store.AddErasure(t.Context(), compliance.Erasure{UserID: person}, h.now.Add(-24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	h.modules.Fail = map[string]error{"erased": errors.New("database down")}
	if _, err := service.Sweep(t.Context()); err == nil {
		t.Error("a failed lookup went unnoticed")
	}
	if pending, _ := h.store.PendingErasures(t.Context()); len(pending) != 1 {
		t.Errorf("pending %v, want the record kept", pending)
	}
}

// A deletion that fails after identity ended the account is audited by
// whoever asked for it, and the sweep finishes it.
func TestADeletionThatFailsAfterTheAccountEndedIsAudited(t *testing.T) {
	h := newHarness(t, nil)
	person := uuid.NewV7()
	deps := h.modules.Deps(h.store, h.acting, h.data)
	deps.Accounts = halted{Modules: h.modules, cancel: func() {}, fail: errors.New("the avatar's files are left")}
	_, err := compliance.NewService(deps, compliance.Fixed{}).DeleteAccount(as(identity.RoleAdmin), person)
	if err == nil {
		t.Fatal("a failed step went unnoticed")
	}
	if len(h.modules.Entries) != 1 || h.modules.Entries[0].Action != audit.UserDeleted {
		t.Errorf("audit %+v, want the deletion", h.modules.Entries)
	}
	if _, err := h.service.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	pending, _ := h.store.PendingErasures(t.Context())
	if len(pending) != 0 || len(h.data.Erased) != 1 {
		t.Errorf("after the sweep: pending %v, the data part erased %d times", pending, len(h.data.Erased))
	}
}

// An erasure of a person a legal hold covers names what it kept (GDPR
// Art. 17(3)(e)), and the audit entry says so; without a hold it keeps
// nothing more.
func TestAnErasureNamesWhatAHoldKeeps(t *testing.T) {
	person := uuid.NewV7()
	h := newHarness(t, compliancetest.Hold{
		Now:       chat.Held{{ID: uuid.NewV7(), Custodians: []uuid.UUID{person}}},
		Custodian: 1,
	})
	h.modules.Held = records.HeldCounts{Messages: 4, Reactions: 2}
	kept, err := h.service.DeleteAccount(as(identity.RoleAdmin), person)
	if err != nil {
		t.Fatal(err)
	}
	want := []compliance.Kept{{Item: compliance.KeptMessages, Count: 4}, {Item: compliance.KeptReactions, Count: 2}, {Item: compliance.KeptCustodian, Count: 1}}
	if !slices.Equal(kept, want) {
		t.Errorf("kept %+v, want %+v", kept, want)
	}
	if e := h.modules.Entries; len(e) != 1 || e[0].Details["kept.messages"] != "4" || e[0].Details["kept.custodian"] != "1" {
		t.Errorf("audit %+v", e)
	}

	free := newHarness(t, nil)
	free.modules.Held = records.HeldCounts{Messages: 4}
	if kept, err := free.service.DeleteAccount(as(identity.RoleAdmin), uuid.NewV7()); err != nil || len(kept) != 0 {
		t.Errorf("without a hold: %+v, %v", kept, err)
	}
}
