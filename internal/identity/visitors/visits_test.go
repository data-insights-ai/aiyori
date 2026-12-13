// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package visitors_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/records"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
	"github.com/data-insights-ai/aiyori/internal/identity/sessions"
	"github.com/data-insights-ai/aiyori/internal/identity/visitors"
)

func demoOn(maxVisitors int, perAddress identity.Limiter) identity.Option {
	return identity.WithDemo(identity.DemoSettings{Language: "de", MaxVisitors: maxVisitors, PerAddress: perAddress})
}

func TestDemoModeOffShowsAndAllowsNothingOfTheDemo(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	if _, err := h.visitors.StartDemoVisit(identitytest.From("203.0.113.7"), "Firefox"); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("a visit outside demo mode = %v, want ErrNotFound", err)
	}
	if ended, err := h.visitors.EndedDemoVisitors(ctx); err != nil || ended != nil {
		t.Errorf("ended visitors outside demo mode = %v, %v", ended, err)
	}
	if err := h.visitors.ForgetDemoVisitor(ctx, uuid.New()); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("forgetting outside demo mode = %v, want ErrNotFound", err)
	}
	if err := h.Service.CheckDemo(ctx); err != nil {
		t.Errorf("an empty database is refused: %v", err)
	}
}

func TestADemoVisitIsANewMemberWithAMadeUpName(t *testing.T) {
	h := newHarness(t, demoOn(10, nil))
	ctx := context.Background()
	first, err := h.visitors.StartDemoVisit(identitytest.From("203.0.113.7"), "Firefox")
	if err != nil {
		t.Fatal(err)
	}
	second, err := h.visitors.StartDemoVisit(identitytest.From("203.0.113.7"), "Firefox")
	if err != nil {
		t.Fatal(err)
	}
	if first.User.ID == second.User.ID || first.User.Email == second.User.Email {
		t.Error("two visits share an account")
	}
	u := first.User
	if u.Role != identity.RoleMember || !strings.HasSuffix(u.Email, "@demo.invalid") || len(strings.Fields(u.DisplayName)) != 2 {
		t.Errorf("visitor = %+v", u)
	}
	if p, _ := identity.PrincipalFrom(h.As(first.Token)); p.UserID != u.ID {
		t.Errorf("signed in as %v", p.UserID)
	}
	if err := h.Service.CheckDemo(ctx); err != nil {
		t.Errorf("demo mode refuses its own database: %v", err)
	}
}

func TestDemoVisitsAreBoundedPerAddressAndInAll(t *testing.T) {
	h := newHarness(t, demoOn(2, identitytest.NewBudget(1)))
	if _, err := h.visitors.StartDemoVisit(identitytest.From("203.0.113.7"), "Firefox"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.visitors.StartDemoVisit(identitytest.From("203.0.113.7"), "Firefox"); !errors.Is(err, identity.ErrRateLimited) {
		t.Errorf("a second visit from one address = %v, want ErrRateLimited", err)
	}
	if _, err := h.visitors.StartDemoVisit(identitytest.From("203.0.113.8"), "Firefox"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.visitors.StartDemoVisit(identitytest.From("203.0.113.9"), "Firefox"); !errors.Is(err, identity.ErrRateLimited) {
		t.Errorf("a visit past the cap = %v, want ErrRateLimited", err)
	}
}

// A visit ends with its session, however it ends; the api then erases the
// visitor and identity forgets the account.
func TestAVisitEndsWithItsSessionAndIsForgotten(t *testing.T) {
	h := newHarness(t, demoOn(10, nil))
	ctx := context.Background()
	left, _ := h.visitors.StartDemoVisit(identitytest.From("203.0.113.7"), "Firefox")
	idle, _ := h.visitors.StartDemoVisit(identitytest.From("203.0.113.8"), "Firefox")
	if ended, _ := h.visitors.EndedDemoVisitors(ctx); len(ended) != 0 {
		t.Fatalf("live visits ended: %v", ended)
	}
	if err := sessions.New(h.Service, h.Store).Logout(h.As(left.Token)); err != nil {
		t.Fatal(err)
	}
	if ended, _ := h.visitors.EndedDemoVisitors(ctx); !slices.Equal(ended, []uuid.UUID{left.User.ID}) {
		t.Errorf("after sign-out ended = %v", ended)
	}
	if !endedFor(h.Store.Events(), left.User.ID) {
		t.Errorf("the sign-out wrote no session.ended: %v", h.Store.Events())
	}
	h.Advance(8 * 24 * time.Hour)
	ended, _ := h.visitors.EndedDemoVisitors(ctx)
	if !slices.Contains(ended, idle.User.ID) {
		t.Errorf("an idle visit did not end: %v", ended)
	}

	// Only an erased visitor is forgotten.
	if err := h.visitors.ForgetDemoVisitor(ctx, left.User.ID); err != nil {
		t.Fatal(err)
	}
	if ids, _ := h.Store.DemoAccountIDs(ctx); !slices.Contains(ids, left.User.ID) {
		t.Error("a visitor was forgotten before its erasure")
	}
	if err := records.New(h.Service, h.Store).EraseAccount(ctx, left.User.ID); err != nil {
		t.Fatal(err)
	}
	if err := h.visitors.ForgetDemoVisitor(ctx, left.User.ID); err != nil {
		t.Fatal(err)
	}
	if ids, _ := h.Store.DemoAccountIDs(ctx); slices.Contains(ids, left.User.ID) {
		t.Error("the erased visitor's account is still there")
	}
}

// The personas only author the seed: the reset mints their keys, nothing
// public signs in as them, and no sweep takes them for visitors.
func TestPersonasGetKeysOnlyFromTheReset(t *testing.T) {
	h := newHarness(t, demoOn(10, nil))
	ctx := context.Background()
	creds, err := h.visitors.MintDemoPersonaKeys(ctx, h.Now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(creds) != len(visitors.DemoPersonas) {
		t.Fatalf("%d credentials", len(creds))
	}
	for _, c := range creds {
		kc, err := h.AsKey(c.Token)
		if err != nil {
			t.Fatal(err)
		}
		p, _ := identity.PrincipalFrom(kc)
		if p.UserID != c.Persona.ID || slices.ContainsFunc(p.Scopes, identity.IsAdminScope) != (c.Persona.Role == identity.RoleAdmin) {
			t.Errorf("%s: principal %+v", c.Persona.DisplayName, p)
		}
	}
	if _, err := h.visitors.MintDemoPersonaKeys(ctx, h.Now.Add(time.Hour)); err != nil {
		t.Errorf("a second reset fails: %v", err)
	}
	if ended, _ := h.visitors.EndedDemoVisitors(ctx); len(ended) != 0 {
		t.Errorf("personas taken for ended visitors: %v", ended)
	}

	off := h.Restart()
	if err := off.CheckDemo(ctx); !errors.Is(err, identity.ErrDemoAccounts) {
		t.Errorf("start outside demo mode on a demo database = %v, want ErrDemoAccounts", err)
	}
	admin, _ := h.AsKeyIn(creds[0].Token, identity.ScopeIdentityWrite)
	if _, err := accounts.New(off, h.Store).DisableUser(admin, creds[1].Persona.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := accounts.New(off, h.Store).EnableUser(admin, creds[1].Persona.ID); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("enabling a persona outside demo mode = %v, want ErrForbidden", err)
	}
}

// Demo mode never opens a workspace to anyone: on a database with
// accounts and no demo account, the api does not start.
func TestDemoModeRefusesAWorkspacesDatabase(t *testing.T) {
	h := newHarness(t)
	h.Admin()
	if err := h.Restart(demoOn(10, nil)).CheckDemo(context.Background()); !errors.Is(err, identity.ErrNotADemo) {
		t.Errorf("demo mode on a workspace = %v, want ErrNotADemo", err)
	}
}

func TestDemoModeRefusesWhatSendsDataOutOrOutlivesTheVisit(t *testing.T) {
	h := newHarness(t, demoOn(10, nil))
	visit, _ := h.visitors.StartDemoVisit(identitytest.From("203.0.113.7"), "Firefox")
	personal := serviceaccounts.NewAssistantAccount{ID: uuid.NewV7(), DisplayName: "Helper", OwnerID: &visit.User.ID, CreatedBy: visit.User.ID}
	if _, err := h.ServiceAccounts.CreateAssistantAccount(context.Background(), personal); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a personal assistant in demo mode = %v, want ErrForbidden", err)
	}
}

// endedFor reports whether events hold session.ended for user, on the
// user's own topic.
func endedFor(events []identity.Event, user uuid.UUID) bool {
	return slices.Contains(events, identity.Event{Type: identity.SessionEnded, Topic: identity.UserTopic(user), UserID: user})
}

// A second visit from the same browser ends the first visit's session: its
// cookie is gone, and the visit is erased as an ended one.
func TestASecondVisitEndsTheBrowsersFirst(t *testing.T) {
	log, told := &audittest.Recorder{}, &[]uuid.UUID{}
	h := newHarness(t, demoOn(10, nil), identity.WithAudit(log),
		identity.WithSessionsEnded(func(_ context.Context, user uuid.UUID) { *told = append(*told, user) }))
	first, err := h.visitors.StartDemoVisit(identitytest.From("203.0.113.7"), "Firefox")
	if err != nil {
		t.Fatal(err)
	}
	held, _ := identity.PrincipalFrom(h.As(first.Token))
	second, err := h.visitors.StartDemoVisit(identity.WithPrincipal(identitytest.From("203.0.113.7"), held), "Firefox")
	if err != nil {
		t.Fatal(err)
	}
	if ended, _ := h.visitors.EndedDemoVisitors(context.Background()); !slices.Equal(ended, []uuid.UUID{first.User.ID}) {
		t.Errorf("ended visitors %v, want the first %v", ended, first.User.ID)
	}
	audited := slices.ContainsFunc(log.Entries(), func(e audit.Entry) bool {
		return e.Action == audit.SessionRevoked && e.Target == identity.SessionTarget(first.SessionID) && e.Details["replacedBy"] == second.SessionID.String()
	})
	if !audited || !slices.Equal(*told, []uuid.UUID{first.User.ID}) {
		t.Errorf("audited %v, realtime told of %v", audited, *told)
	}
}
