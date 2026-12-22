// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compliance_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/compliance"
	"github.com/data-insights-ai/aiyori/internal/compliance/compliancetest"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// overlapping is identity for two requests to delete one account: the
// first runs the second's at the moment it names, and the second is
// refused with refusal.
type overlapping struct {
	*compliancetest.Modules
	// before runs when the first is about to end the account, after when
	// it has ended it.
	before, after func()
	refusal       error
	calls         int
}

func (o *overlapping) EraseAccount(ctx context.Context, id uuid.UUID) error {
	if o.calls++; o.calls > 1 {
		return o.refusal
	}
	for _, step := range []func() error{
		func() error { o.before(); return nil },
		func() error { return o.Modules.EraseAccount(ctx, id) },
		func() error { o.after(); return nil },
	} {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

// Two requests delete one account at once and the second is refused,
// before the first ended the account or after: the deletion is in the audit
// log once, by the first, and its record stays until the erasure is done.
func TestOfTwoDeletionsAtOnceTheOneThatEndedTheAccountIsAudited(t *testing.T) {
	nothing := func() {}
	t.Run("refused before", func(t *testing.T) {
		refusedBeside(t, identity.ErrConflict, func(o *overlapping, second func()) { o.before, o.after = second, nothing })
	})
	t.Run("refused after", func(t *testing.T) {
		refusedBeside(t, identity.ErrNotFound, func(o *overlapping, second func()) { o.before, o.after = nothing, second })
	})
}

// refusedBeside runs a deletion that fails in chat, with a second one,
// refused, at the moment at sets, and then the sweep.
func refusedBeside(t *testing.T, refusal error, at func(*overlapping, func())) {
	h := newHarness(t, nil)
	first, second, person := as(identity.RoleAdmin), as(identity.RoleAdmin), uuid.NewV7()
	identities := &overlapping{Modules: h.modules, refusal: refusal}
	deps := h.modules.Deps(h.store, h.acting, h.data)
	deps.Accounts = identities
	service := compliance.NewService(deps, compliance.Fixed{}, compliance.WithClock(func() time.Time {
		h.now = h.now.Add(time.Second)
		return h.now
	}))
	at(identities, func() {
		_, err := service.DeleteAccount(second, person)
		if !errors.Is(err, refusal) {
			t.Errorf("the second request: %v, want %v", err, refusal)
		}
		pending, _ := h.store.PendingErasures(t.Context())
		if slices.Contains(h.modules.Ended, person) != (len(pending) == 1) {
			t.Errorf("after the refusal pending %+v, want the record only of an account that ended", pending)
		}
	})
	h.modules.Fail = map[string]error{"chat": errors.New("chat down")}
	if _, err := service.DeleteAccount(first, person); err == nil {
		t.Error("a failed step went unnoticed")
	}
	if pending, err := h.store.PendingErasures(t.Context()); err != nil || len(pending) != 1 {
		t.Errorf("pending %+v, %v; want the erasure to finish", pending, err)
	}
	h.modules.Fail = nil
	if _, err := h.service.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	p, _ := identity.PrincipalFrom(first)
	if e := h.modules.Entries; len(e) != 1 || e[0].Action != audit.UserDeleted || e[0].Actor != p.UserID {
		t.Errorf("audit %+v, want one deletion by %s", e, p.UserID)
	}
	if len(h.data.Erased) != 1 {
		t.Errorf("the data part erased %d times, want once", len(h.data.Erased))
	}
}

// late is identity for a request during whose check, or whose ending of
// the account, another one runs.
type late struct {
	*compliancetest.Modules
	check, erase func() error
}

func (l *late) CheckDeletion(ctx context.Context, id uuid.UUID) error {
	if err := l.Modules.CheckDeletion(ctx, id); err != nil {
		return err
	}
	return l.once(&l.check)
}

func (l *late) EraseAccount(ctx context.Context, id uuid.UUID) error {
	if err := l.once(&l.erase); err != nil {
		return err
	}
	return l.Modules.EraseAccount(ctx, id)
}

func (*late) once(f *func() error) error {
	run := *f
	*f = nil
	if run == nil {
		return nil
	}
	return run()
}

// A request that was checked before another one ended the account, and is
// recorded after it, ended nothing: it is refused, audits nothing and
// changes no record, whether the other one's erasure is done or not.
func TestADeletionThatComesTooLateAuditsNothing(t *testing.T) {
	for name, fail := range map[string]map[string]error{"the other is done": nil, "the other stopped half way": {"chat": errors.New("chat down")}} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, nil)
			first, person := as(identity.RoleAdmin), uuid.NewV7()
			identities := &late{Modules: h.modules}
			deps := h.modules.Deps(h.store, h.acting, h.data)
			deps.Accounts = identities
			service := compliance.NewService(deps, compliance.Fixed{})
			h.modules.Fail = fail
			var before []compliance.Erasure
			identities.check = func() error {
				_, err := service.DeleteAccount(first, person)
				if (err != nil) != (fail != nil) {
					t.Errorf("the first request: %v", err)
				}
				before, err = h.store.PendingErasures(t.Context())
				return err
			}
			if _, err := service.DeleteAccount(as(identity.RoleAdmin), person); !errors.Is(err, identity.ErrNotFound) {
				t.Errorf("the late request: %v, want ErrNotFound", err)
			}
			p, _ := identity.PrincipalFrom(first)
			if e := h.modules.Entries; len(e) != 1 || e[0].Actor != p.UserID {
				t.Errorf("audit %+v, want one deletion by %s", e, p.UserID)
			}
			after, err := h.store.PendingErasures(t.Context())
			if err != nil || len(after) != len(fail) || !reflect.DeepEqual(after, before) {
				t.Errorf("pending %+v, %v; want it as the first left it: %+v", after, err, before)
			}
		})
	}
}

// A request refused once another one ended the account keeps the record of
// the erasure, which is not done yet.
func TestADeletionRefusedOnceTheAccountEndedKeepsTheRecord(t *testing.T) {
	h := newHarness(t, nil)
	person := uuid.NewV7()
	identities := &late{Modules: h.modules}
	deps := h.modules.Deps(h.store, h.acting, h.data)
	deps.Accounts = identities
	service := compliance.NewService(deps, compliance.Fixed{}, compliance.WithClock(func() time.Time { return h.now }))
	h.modules.Fail = map[string]error{"chat": errors.New("chat down")}
	identities.erase = func() error {
		if _, err := service.DeleteAccount(as(identity.RoleAdmin), person); err == nil {
			t.Error("a failed step went unnoticed")
		}
		return identity.ErrConflict
	}
	if _, err := service.DeleteAccount(as(identity.RoleAdmin), person); !errors.Is(err, identity.ErrConflict) {
		t.Errorf("the refused request: %v", err)
	}
	if pending, err := h.store.PendingErasures(t.Context()); err != nil || len(pending) != 1 || len(h.modules.Entries) != 1 {
		t.Errorf("pending %+v, %v, audit %+v; want the erasure to finish and one entry", pending, err, h.modules.Entries)
	}
}

// A deletion that another request or the sweep recorded and finished
// already is not recorded again by the request that comes late.
func TestADeletionFinishedByAnotherIsNotAuditedTwice(t *testing.T) {
	h := newHarness(t, nil)
	person := uuid.NewV7()
	deps := h.modules.Deps(h.store, h.acting, h.data)
	deps.Accounts = &overlapping{Modules: h.modules, before: func() {}, after: func() {
		h.modules.Events = []audit.Event{{Action: audit.UserDeleted, Target: "users/" + person.String()}}
		if err := h.store.FinishErasure(t.Context(), person); err != nil {
			t.Error(err)
		}
	}}
	if _, err := compliance.NewService(deps, compliance.Fixed{}).DeleteAccount(as(identity.RoleAdmin), person); err != nil {
		t.Fatal(err)
	}
	pending, _ := h.store.PendingErasures(t.Context())
	if len(h.modules.Entries) != 0 || len(pending) != 0 {
		t.Errorf("audit %+v, pending %+v; want none", h.modules.Entries, pending)
	}
}
