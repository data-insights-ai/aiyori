// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"context"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// visitorsCases are what a visitors.Store holds of demo accounts.
var visitorsCases = cases{
	{"demo accounts are listed oldest first; visitors counted with the erased ones", demoAccounts},
	{"a visit ends with its last live session", endedVisitors},
	{"an erased visitor is forgotten, nobody else", forgottenVisitors},
}

// demo stores a person named name as a demo account of kind, added at
// minute.
func demo(t *testing.T, s Store, name string, kind identity.DemoKind, minute int) identity.User {
	t.Helper()
	u := person(t, s, name, minute)
	if err := s.AddDemoAccount(t.Context(), u.ID, kind, at(minute)); err != nil {
		t.Fatal(err)
	}
	return u
}

func demoAccounts(t *testing.T, s Store) {
	ctx := t.Context()
	later := demo(t, s, "Vic", identity.DemoVisitor, 5)
	persona := demo(t, s, "Pia", identity.DemoPersona, 1)
	erased := demo(t, s, "Val", identity.DemoVisitor, 3)
	person(t, s, "Ada", 0)
	if err := inTx(t, s, func(ctx context.Context, tx Store) error { return tx.LockDemoAccounts(ctx) }); err != nil {
		t.Fatal(err)
	}
	if _, err := s.EraseUser(ctx, erased.ID, at(6)); err != nil {
		t.Fatal(err)
	}
	if got, want := must(s.DemoAccountIDs(ctx))(t), []uuid.UUID{persona.ID, erased.ID, later.ID}; !slices.Equal(got, want) {
		t.Errorf("demo accounts %v, want oldest first %v", got, want)
	}
	if n := must(s.CountDemoVisitors(ctx))(t); n != 2 {
		t.Errorf("visitors %d, want 2 with the erased one", n)
	}
}

func endedVisitors(t *testing.T, s Store) {
	ctx := t.Context()
	idle, active := demo(t, s, "Ida", identity.DemoVisitor, 1), demo(t, s, "Avi", identity.DemoVisitor, 2)
	signedOut, never := demo(t, s, "Sol", identity.DemoVisitor, 3), demo(t, s, "Nev", identity.DemoVisitor, 4)
	demo(t, s, "Pia", identity.DemoPersona, 5)
	session(t, s, idle.ID, nil, 6)
	x := session(t, s, active.ID, nil, 6)
	if err := s.TouchSession(ctx, x.ID, at(30)); err != nil {
		t.Fatal(err)
	}
	gone := session(t, s, signedOut.ID, nil, 30)
	if err := s.RevokeSession(ctx, gone.ID, signedOut.ID, at(31)); err != nil {
		t.Fatal(err)
	}
	got := must(s.EndedDemoVisitors(ctx, at(40), at(20)))(t)
	if want := []uuid.UUID{idle.ID, signedOut.ID, never.ID}; !slices.Equal(got, want) {
		t.Errorf("ended %v, want %v", got, want)
	}
	if got := must(s.EndedDemoVisitors(ctx, at(30).Add(24*time.Hour), at(0)))(t); !slices.Contains(got, active.ID) {
		t.Errorf("a visitor whose session expired still lives: %v", got)
	}
}

func forgottenVisitors(t *testing.T, s Store) {
	ctx := t.Context()
	visitor, persona := demo(t, s, "Vic", identity.DemoVisitor, 1), demo(t, s, "Pia", identity.DemoPersona, 2)
	live := demo(t, s, "Val", identity.DemoVisitor, 3)
	helper := assistant(t, s, "Bot", visitor.ID, nil, 4)
	p := oidc(t, s, "ID", "https://id.example", "aiyori")
	link(t, s, visitor.ID, p, "vic", 5)
	for _, u := range []identity.User{visitor, persona} {
		if _, err := s.EraseUser(ctx, u.ID, at(6)); err != nil {
			t.Fatal(err)
		}
	}
	for _, u := range []identity.User{visitor, persona, live} {
		if err := s.ForgetDemoVisitor(ctx, u.ID); err != nil {
			t.Fatal(err)
		}
	}
	if got := must(s.DemoAccountIDs(ctx))(t); !slices.Equal(got, []uuid.UUID{persona.ID, live.ID}) {
		t.Errorf("demo accounts %v, want the persona and the live visitor", got)
	}
	if got := must(s.ErasedIDs(ctx))(t); !slices.Equal(got, []uuid.UUID{persona.ID}) {
		t.Errorf("erased %v, want the persona alone", got)
	}
	_, err := s.SignOnLinkBySubject(ctx, p.ID, "vic")
	notFound(t, "a forgotten visitor's link", err)
	if _, err := s.UserByID(ctx, helper.ID); err != nil {
		t.Errorf("the assistant the visitor made: %v", err)
	}
}
