// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compliance_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/compliance"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// A visitor's erasure ends the account, has every part remove its traces
// of the visitor's messages and channels while they still name it, runs
// the account's deletion, then chat's removal of what people keep, then
// forgets the account, auditing nothing; one that crashed midway is
// recorded as a visitor's, so the next sweep finishes it whole.
func TestErasingADemoVisitor(t *testing.T) {
	h := newHarness(t, nil)
	if err := h.service.EraseVisitor(context.Background(), uuid.NewV7()); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("a visitor's erasure outside demo mode = %v, want ErrNotFound", err)
	}
	demo := demoService(h)
	visitor := uuid.NewV7()
	trace := records.VisitorTrace{Messages: []uuid.UUID{uuid.NewV7()}, Touched: []uuid.UUID{uuid.NewV7()}, Created: []uuid.UUID{uuid.NewV7()}}
	h.modules.Trace = trace
	h.modules.Fail = map[string]error{"chat visitor": errors.New("database down")}
	if err := demo.EraseVisitor(context.Background(), visitor); err == nil {
		t.Fatal("a failed step went unnoticed")
	}
	if pending, _ := h.store.PendingErasures(context.Background()); len(pending) != 1 || !pending[0].Visitor {
		t.Fatalf("pending %+v, want the visitor's erasure kept", pending)
	}
	h.modules.Fail, h.modules.Calls, h.data.Traced = nil, nil, nil
	if _, err := demo.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := []string{"identity", "chat trace", "acting traces", "data traces", "acting", "chat", "notifications", "data", "chat visitor", "forget visitor"}
	if !slices.Equal(h.modules.Calls, want) {
		t.Errorf("calls %v, want %v", h.modules.Calls, want)
	}
	if len(h.data.Traced) != 1 || h.data.Traced[0].Person != visitor || !h.data.Traced[0].Visitor ||
		!slices.Equal(h.data.Traced[0].Trace.Created, trace.Created) || string(h.data.Traced[0].Kept) != `["kept"]` {
		t.Errorf("traces %+v, want the visitor's with chat's trace and what the part kept", h.data.Traced)
	}
	if len(h.modules.Entries) != 0 {
		t.Errorf("a visitor's erasure was audited: %+v", h.modules.Entries)
	}
	if pending, _ := h.store.PendingErasures(context.Background()); len(pending) != 0 {
		t.Errorf("pending %v", pending)
	}
}

// A visitor's erasure handles identity's answers as an account's
// deletion does: a refusal comes back and erases nothing, and an account
// gone already is done; neither stays pending.
func TestAVisitorsErasureThatIdentityEnds(t *testing.T) {
	h := newHarness(t, nil)
	demo := demoService(h)
	for _, tc := range []struct {
		fail, want error
	}{{identity.ErrInvalidInput, identity.ErrInvalidInput}, {identity.ErrNotFound, nil}} {
		h.modules.Calls, h.modules.Fail = nil, map[string]error{"identity": tc.fail}
		if err := demo.EraseVisitor(context.Background(), uuid.NewV7()); !errors.Is(err, tc.want) || (tc.want == nil && err != nil) {
			t.Errorf("identity answering %v: %v, want %v", tc.fail, err, tc.want)
		}
		if !slices.Equal(h.modules.Calls, []string{"identity"}) {
			t.Errorf("identity answering %v: calls %v", tc.fail, h.modules.Calls)
		}
		if pending, _ := h.store.PendingErasures(context.Background()); len(pending) != 0 {
			t.Errorf("identity answering %v: pending %v", tc.fail, pending)
		}
	}
}

// demoService is the harness's service in demo mode.
func demoService(h *harness) *compliance.Service {
	deps := h.modules.Deps(h.store, h.acting, h.data)
	h.modules.DemoMode = true
	return compliance.NewService(deps, compliance.Fixed{}, compliance.WithClock(func() time.Time { return h.now }))
}
