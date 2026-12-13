// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/sessions"
)

func (h *harness) login(credentialID, handle []byte) (identity.SignedIn, error) {
	start, err := h.accounts.BeginLogin(context.Background(), false)
	if err != nil {
		h.t.Fatal(err)
	}
	answer := identitytest.Answer{Challenge: identitytest.Challenge(start.Options), CredentialID: credentialID, Handle: handle}
	return h.accounts.FinishLogin(context.Background(), start.CeremonyID, answer.Encode(), "Safari on iPhone")
}

func TestAPersonSignsInWithTheirPasskey(t *testing.T) {
	h := newHarness(t)
	invite, _ := h.invitations.Bootstrap(context.Background(), "bob@example.org", identity.RoleMember)
	registered, credentialID := h.register(invite.Link, "Bob")

	signedIn, err := h.login(credentialID, registered.User.Handle)
	if err != nil {
		t.Fatal(err)
	}
	if signedIn.User.ID != registered.User.ID || signedIn.Token == registered.Token {
		t.Errorf("signed in as %v with token reuse %v", signedIn.User.ID, signedIn.Token == registered.Token)
	}
	if _, err := h.login([]byte{99}, registered.User.Handle); !errors.Is(err, identity.ErrCeremonyFailed) {
		t.Errorf("unknown passkey: %v, want ErrCeremonyFailed", err)
	}
}

func TestADisabledAccountCannotSignInOrUseItsSessions(t *testing.T) {
	h := newHarness(t)
	invite, _ := h.invitations.Bootstrap(context.Background(), "bob@example.org", identity.RoleMember)
	registered, credentialID := h.register(invite.Link, "Bob")
	_ = h.store.SetUserDisabled(context.Background(), registered.User.ID, &h.now)

	if _, err := h.login(credentialID, registered.User.Handle); !errors.Is(err, identity.ErrCeremonyFailed) {
		t.Errorf("sign-in: %v, want ErrCeremonyFailed", err)
	}
	if _, err := h.service.Authenticate(context.Background(), registered.Token); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("session: %v, want ErrUnauthenticated", err)
	}
}

func TestASessionEndsWhenIdleOrTooOld(t *testing.T) {
	h := newHarness(t)
	invite, _ := h.invitations.Bootstrap(context.Background(), "bob@example.org", identity.RoleMember)
	idle, _ := h.register(invite.Link, "Bob")

	h.advance(7 * 24 * time.Hour)
	if _, err := h.service.Authenticate(context.Background(), idle.Token); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("after 7 idle days: %v, want ErrUnauthenticated", err)
	}

	h2 := newHarness(t)
	invite2, _ := h2.invitations.Bootstrap(context.Background(), "carol@example.org", identity.RoleMember)
	used, _ := h2.register(invite2.Link, "Carol")
	for range 5 { // day 25
		h2.advance(5 * 24 * time.Hour)
		if _, err := h2.service.Authenticate(context.Background(), used.Token); err != nil {
			t.Fatalf("a session used every 5 days ended at %v: %v", h2.now, err)
		}
	}
	h2.advance(5 * 24 * time.Hour) // day 30
	if _, err := h2.service.Authenticate(context.Background(), used.Token); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("after 30 days: %v, want ErrUnauthenticated", err)
	}
}

func TestTheStoredUserAgentIsBoundedAndValid(t *testing.T) {
	h := newHarness(t)
	invite, _ := h.invitations.Bootstrap(context.Background(), "bob@example.org", identity.RoleMember)
	start, _ := h.accounts.BeginRegistration(context.Background(), tokenOf(t, invite.Link), "Bob", "Laptop")
	answer := identitytest.Answer{Challenge: identitytest.Challenge(start.Options), CredentialID: []byte{1}, Handle: identitytest.Handle(start.Options)}
	long := strings.Repeat("ä", 400) + "\xff"
	signedIn, err := h.accounts.FinishRegistration(context.Background(), start.CeremonyID, answer.Encode(), long)
	if err != nil {
		t.Fatal(err)
	}
	views, _ := sessions.New(h.service, h.store).Sessions(h.as(signedIn.Token))
	if ua := views[0].UserAgent; len(ua) > 300 || !utf8.ValidString(ua) {
		t.Errorf("stored user agent has %d bytes, valid %v", len(ua), utf8.ValidString(ua))
	}
}

// Sign-ins start without a caller, and each keeps its ceremony in Redis
// until it ends or expires. A client prefix (an IPv4 address, an IPv6
// /64) starts at most its limit; past it, a start is refused before it
// keeps anything, and another prefix still signs in. Starts in all have a
// high backstop, which a start bound to an invitation does not count
// against: its token is unguessable, so an attacker cannot use it to lock
// the invited out.
func TestStartsPastTheLimitAreRefusedBeforeTheyKeepAnything(t *testing.T) {
	perPrefix, all := identitytest.NewBudget(2), identitytest.NewBudget(3)
	h := newHarness(t, identity.WithStartLimits(perPrefix, all))
	from := func(ip string) context.Context {
		return audit.WithRequest(context.Background(), audit.Request{IP: ip})
	}
	attacker, neighbor, other := from("2001:db8:1:2::1"), from("2001:db8:1:2:ffff::9"), from("192.0.2.7")
	if _, err := h.accounts.BeginLogin(attacker, false); err != nil {
		t.Fatal(err)
	}
	if _, err := h.accounts.BeginLogin(neighbor, false); err != nil {
		t.Fatal(err)
	}
	kept := h.ceremonies.Len()
	if _, err := h.accounts.BeginLogin(attacker, false); !errors.Is(err, identity.ErrRateLimited) {
		t.Errorf("a third sign-in from one /64: %v, want ErrRateLimited", err)
	}
	if h.ceremonies.Len() != kept {
		t.Errorf("a refused start kept a ceremony: %d, want %d", h.ceremonies.Len(), kept)
	}
	if _, err := h.accounts.BeginLogin(other, false); err != nil {
		t.Errorf("a sign-in from another address: %v", err)
	}
	if _, err := h.accounts.BeginLogin(from("198.51.100.1"), false); !errors.Is(err, identity.ErrRateLimited) {
		t.Errorf("a start past the backstop: %v, want ErrRateLimited", err)
	}
	invite, _ := h.invitations.Bootstrap(context.Background(), "bob@example.org", identity.RoleMember)
	if _, err := h.accounts.BeginRegistration(from("203.0.113.5"), tokenOf(t, invite.Link), "Bob", "Laptop"); err != nil {
		t.Errorf("a registration past the backstop: %v, want it to start", err)
	}
	perPrefix.Reset()
	all.Reset()
	if _, err := h.accounts.BeginLogin(attacker, false); err != nil {
		t.Errorf("a sign-in in the next window: %v", err)
	}
}

func TestClientKeyCountsAnIPv6ClientByIts64(t *testing.T) {
	for ip, want := range map[string]string{
		"192.0.2.7":            "192.0.2.7",
		"2001:db8:1:2:ffff::9": "2001:db8:1:2::/64",
		"":                     "unknown",
	} {
		ctx := audit.WithRequest(t.Context(), audit.Request{IP: ip})
		if got := identity.ClientKey(ctx); got != want {
			t.Errorf("ClientKey(%q) = %q, want %q", ip, got, want)
		}
	}
}
