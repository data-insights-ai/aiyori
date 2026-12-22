// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compliance_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/compliance"
	"github.com/data-insights-ai/aiyori/internal/compliance/compliancetest"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// halted is a request whose connection drops while identity ends the
// account: the account ended, the request can do nothing more.
type halted struct {
	*compliancetest.Modules
	cancel context.CancelFunc
	fail   error
}

func (m halted) EraseAccount(ctx context.Context, id uuid.UUID) error {
	if err := m.Modules.EraseAccount(ctx, id); err != nil {
		return err
	}
	m.cancel()
	return m.fail
}

func (m halted) Erased(ctx context.Context, id uuid.UUID) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	return m.Modules.Erased(ctx, id)
}

// A request that is canceled while the account ends is still audited, and
// by it, once.
func TestACanceledDeletionIsAuditedOnce(t *testing.T) {
	h := newHarness(t, nil)
	ctx, cancel := context.WithCancel(as(identity.RoleAdmin))
	deps := h.modules.Deps(h.store, h.acting, h.data)
	deps.Accounts = halted{Modules: h.modules, cancel: cancel, fail: context.Canceled}
	person := uuid.NewV7()
	_, err := compliance.NewService(deps, compliance.Fixed{}).DeleteAccount(ctx, person)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("the canceled request: %v", err)
	}
	if _, err := h.service.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	p, _ := identity.PrincipalFrom(ctx)
	if e := h.modules.Entries; len(e) != 1 || e[0].Action != audit.UserDeleted || e[0].Actor != p.UserID || e[0].Details["by"] != "" {
		t.Errorf("audit %+v, want the deletion by %s", e, p.UserID)
	}
}

// The api that stopped after identity ended the account recorded nothing:
// the sweep names the deletion then, once, by whoever asked for it, and
// says that it was the one that recorded it.
func TestTheSweepAuditsADeletionThatNobodyRecorded(t *testing.T) {
	h := newHarness(t, nil)
	person, admin, key := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	h.modules.Ended = []uuid.UUID{person}
	h.modules.Fail = map[string]error{"chat": errors.New("chat down")}
	err := h.store.AddErasure(t.Context(), compliance.Erasure{UserID: person, RequestedBy: admin, RequestedKey: key}, h.now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.Sweep(t.Context()); err == nil {
		t.Fatal("a failed step went unnoticed")
	}
	h.modules.Fail = nil
	if _, err := h.service.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	e := h.modules.Entries
	if len(e) != 1 || e[0].Action != audit.UserDeleted || e[0].Target != "users/"+person.String() || e[0].Actor != admin || e[0].KeyID != key ||
		e[0].Details["by"] != "sweep" || e[0].Details["requestedAt"] != h.now.Format(time.RFC3339) {
		t.Errorf("audit %+v, want one deletion asked for by %s", e, admin)
	}
}

// A record of the release before names nobody and does not tell whether
// its request was audited: the audit log does, and an entry the sweep
// writes for it names no one.
func TestADeletionOfTheReleaseBeforeIsAuditedOnlyWhenTheLogLacksIt(t *testing.T) {
	for name, logged := range map[string]bool{"in the log": true, "not in the log": false} {
		h := newHarness(t, nil)
		person := uuid.NewV7()
		h.modules.Ended = []uuid.UUID{person}
		if logged {
			h.modules.Events = []audit.Event{{Action: audit.UserDeleted, Target: "users/" + person.String()}}
		}
		if err := h.store.AddErasure(t.Context(), compliance.Erasure{UserID: person}, h.now); err != nil {
			t.Fatal(err)
		}
		if _, err := h.service.Sweep(t.Context()); err != nil {
			t.Fatal(err)
		}
		e, want := h.modules.Entries, 1
		if logged {
			want = 0
		}
		if len(e) != want || want == 1 && e[0].Actor != (uuid.UUID{}) {
			t.Errorf("%s: audit %+v", name, e)
		}
	}
}

// meanwhile is a store on which someone asks for the deletion again while
// the sweep looks at the old, abandoned record.
type meanwhile struct {
	compliance.Store
	again func()
}

func (s meanwhile) PendingErasures(ctx context.Context) ([]compliance.Erasure, error) {
	out, err := s.Store.PendingErasures(ctx)
	s.again()
	return out, err
}

// The sweep drops only the record it read: a deletion asked for anew at
// that moment keeps its own, to be finished if it stops half way.
func TestTheSweepLeavesADeletionAskedForAnew(t *testing.T) {
	h := newHarness(t, nil)
	person, admin := uuid.NewV7(), uuid.NewV7()
	if err := h.store.AddErasure(t.Context(), compliance.Erasure{UserID: person}, h.now.Add(-24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	deps := h.modules.Deps(h.store, h.acting, h.data)
	deps.Store = meanwhile{Store: h.store, again: func() {
		if err := h.store.AddErasure(t.Context(), compliance.Erasure{UserID: person, RequestedBy: admin}, h.now); err != nil {
			t.Error(err)
		}
	}}
	service := compliance.NewService(deps, compliance.Fixed{}, compliance.WithClock(func() time.Time { return h.now }))
	if _, err := service.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	pending, err := h.store.PendingErasures(t.Context())
	if err != nil || len(pending) != 1 || !pending[0].RequestedAt.Equal(h.now) || pending[0].RequestedBy != admin {
		t.Errorf("pending %+v, %v; want the new request's", pending, err)
	}
}

// The sweep names who asked last also when they asked while it ran: the
// entry is made of the record as it is marked, not as the sweep read it.
func TestTheSweepNamesWhoAskedAnewMeanwhile(t *testing.T) {
	h := newHarness(t, nil)
	person, first, second, key := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	if err := h.store.AddErasure(t.Context(), compliance.Erasure{UserID: person, RequestedBy: first}, h.now.Add(-30*time.Minute)); err != nil {
		t.Fatal(err)
	}
	deps := h.modules.Deps(h.store, h.acting, h.data)
	deps.Store = meanwhile{Store: h.store, again: func() {
		if err := h.store.AddErasure(t.Context(), compliance.Erasure{UserID: person, RequestedBy: second, RequestedKey: key}, h.now); err != nil {
			t.Error(err)
		}
		h.modules.Ended = append(h.modules.Ended, person)
	}}
	service := compliance.NewService(deps, compliance.Fixed{}, compliance.WithClock(func() time.Time { return h.now }))
	if _, err := service.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if e := h.modules.Entries; len(e) != 1 || e[0].Actor != second || e[0].KeyID != key || e[0].Details["requestedAt"] != h.now.Format(time.RFC3339) {
		t.Errorf("audit %+v, want one deletion asked for by %s", e, second)
	}
}
