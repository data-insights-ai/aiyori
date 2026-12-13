// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package signon_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/identity/settings"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
)

// A sign-on linked to an account is a way into it: the link needs a fresh
// sign-in when it starts and when the provider sends the browser back, and
// the account's address gets a notice of it, written with the link.
func TestALinkNeedsAFreshSignInAndIsToldToItsOwner(t *testing.T) {
	s := newSignOnHarness(t)
	bob := s.Member()
	if _, err := s.signOns.StartSignOnLink(s.As(bob.Token), nil, s.provider.ID); err != nil {
		t.Fatal(err)
	}
	s.Advance(identity.FreshSession + 1)
	if _, err := s.signOns.FinishSignOn(context.Background(), nil, "Firefox"); !errors.Is(err, identity.ErrSignInAgain) {
		t.Fatalf("a link finished from a stale session: %v, want ErrSignInAgain", err)
	}
	if _, err := s.signOns.StartSignOnLink(s.As(bob.Token), nil, s.provider.ID); !errors.Is(err, identity.ErrSignInAgain) {
		t.Fatalf("a link started from a stale session: %v, want ErrSignInAgain", err)
	}
	carol := s.MailedMember(s.As(s.Admin().Token), "carol@example.org", "Carol")
	if _, err := s.signOns.StartSignOnLink(s.As(carol.Token), nil, s.provider.ID); err != nil {
		t.Fatal(err)
	}
	if out, err := s.signOns.FinishSignOn(context.Background(), nil, "Firefox"); err != nil || !out.Linked {
		t.Fatalf("link: %+v, %v", out, err)
	}
	linked := identity.Notice{UserID: carol.User.ID, Kind: identity.NoticeSignOnLinked, Name: "Example SSO"}
	if got := s.Store.Notices(carol.User.ID); !slices.Contains(got, linked) {
		t.Errorf("notices %+v, want one of the link", got)
	}
}

// A sign-on that uses the provider's own session is no recent sign-in:
// only one that asked the provider to authenticate again (Fresh) is, as a
// passkey's is.
func TestOnlyAFreshSignOnIsARecentSignIn(t *testing.T) {
	s := newSignOnHarness(t)
	s.signUpFor("example.org")
	for _, fresh := range []bool{false, true} {
		out, err := s.signOn(context.Background(), signon.SignOnStart{Fresh: fresh})
		if err != nil || out.SignedIn == nil {
			t.Fatalf("sign-on, fresh %v: %+v, %v", fresh, out, err)
		}
		_, err = s.Service.Kernel().RequireFreshSession(s.As(out.SignedIn.Token))
		if fresh != (err == nil) || !fresh && !errors.Is(err, identity.ErrSignInAgain) {
			t.Errorf("a sign-on, fresh %v, as a recent sign-in: %v", fresh, err)
		}
	}
}

// A sign-on that claims an imported account by its address writes the
// account a notice of the new way in.
func TestAClaimOfAnImportedAccountIsToldToItsAddress(t *testing.T) {
	s := newSignOnHarness(t)
	imported, err := accounts.NewPerson(s.Service.Kernel(), "dora@example.org", "Dora", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Store.InsertUser(t.Context(), imported); err != nil {
		t.Fatal(err)
	}
	s.signUpFor("example.org")
	s.flow.Person.Email = "dora@example.org"
	// No way in is not enough: a member whose passkeys "SSO only" removed,
	// or whose provider an admin deleted, has none either.
	if _, err := s.signOn(context.Background(), signon.SignOnStart{}); !errors.Is(err, identity.ErrSignOnUnknown) {
		t.Fatalf("an account no import marked was claimed: %v", err)
	}
	if err := s.Store.SetClaimable(t.Context(), imported.ID, true); err != nil {
		t.Fatal(err)
	}
	out, err := s.signOn(context.Background(), signon.SignOnStart{})
	if err != nil || out.SignedIn == nil || out.SignedIn.User.ID != imported.ID {
		t.Fatalf("claim: %+v, %v", out, err)
	}
	if still, err := s.Store.Claimable(t.Context(), imported.ID); err != nil || still {
		t.Errorf("still claimable after the claim: %v, %v", still, err)
	}
	claimed := identity.Notice{UserID: imported.ID, Kind: identity.NoticeSignOnLinked, Name: "Example SSO"}
	if got := s.Store.Notices(imported.ID); !slices.Equal(got, []identity.Notice{claimed}) {
		t.Errorf("notices %+v, want one of the claim", got)
	}
}

// An account that has a way in keeps its address even when a provider
// vouches for it: a member's invitation link handed to the member proves
// nothing about the address, but neither does the provider prove that the
// account is not its person's (an account registered so before 0.2.0
// looks the same). The sign-on is refused and every admin is told, so an
// admin decides: once a day, and even when the client went away first.
// An account never used is claimed instead (above).
func TestAVouchedSignOnForTheAddressOfAUsedAccountIsRefusedAndToldToTheAdmins(t *testing.T) {
	s := newSignOnHarness(t)
	if _, err := settings.New(s.Service, s.Store).UpdateWorkspace(s.admin, settings.Change{Invitations: new(identity.WhoEveryone)}); err != nil {
		t.Fatal(err)
	}
	bob := s.Member()
	rows, err := s.Invitations.Invites(s.As(bob.Token), []invitations.InviteRequest{{Email: "carol@example.org", Role: identity.RoleMember}})
	if err != nil || rows[0].Err != nil || rows[0].Issued.Link == "" {
		t.Fatalf("a member's invitation with its link: %+v, %v", rows, err)
	}
	registered, _ := s.Register(rows[0].Issued.Link, "Carol")
	s.signUpFor("example.org")
	admin, _ := identity.PrincipalFrom(s.admin)
	told := identity.Notice{UserID: admin.UserID, Kind: identity.NoticeSignOnRefused, Name: "Example SSO", Previous: "carol@example.org"}
	refusals := func() int {
		return len(slices.DeleteFunc(s.Store.Notices(admin.UserID), func(n identity.Notice) bool { return n != told }))
	}
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	for i, want := range []int{1, 1, 2} {
		if i == 2 {
			s.Advance(24 * time.Hour)
		}
		if _, err := s.signOns.StartSignOn(context.Background(), nil, s.provider.ID, signon.SignOnStart{}); err != nil {
			t.Fatal(err)
		}
		if out, err := s.signOns.FinishSignOn(gone, nil, "Firefox"); !errors.Is(err, identity.ErrSignOnUnknown) {
			t.Fatalf("vouched sign-on %d: %+v, %v", i, out, err)
		}
		if got := refusals(); got != want {
			t.Errorf("after sign-on %d the admin has %d refusals, want %d", i, got, want)
		}
	}
	kept, err := s.Store.UserByID(t.Context(), registered.User.ID)
	if err != nil || kept.Disabled || kept.Email != "carol@example.org" {
		t.Fatalf("the registered account: %+v, %v", kept, err)
	}
}
