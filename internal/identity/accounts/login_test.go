// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package accounts_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
)

// brokenCeremonies fails like a Redis that is down.
type brokenCeremonies struct{ identity.Ceremonies }

var errDown = errors.New("redis: connection refused")

func (brokenCeremonies) Take(context.Context, string) (identity.Ceremony, error) {
	return identity.Ceremony{}, errDown
}

func TestAFailingStoreIsNotAFailedPasskey(t *testing.T) {
	store := identitytest.NewStore()
	service, err := identity.NewService(store, brokenCeremonies{identitytest.NewCeremonies()}, &identitytest.Authenticator{},
		identitytest.Settings())
	if err != nil {
		t.Fatal(err)
	}
	_, err = accounts.New(service, store).FinishLogin(context.Background(), "any", []byte("{}"), "")
	if !errors.Is(err, errDown) || errors.Is(err, identity.ErrCeremonyFailed) {
		t.Errorf("got %v, want the store's error, not ErrCeremonyFailed", err)
	}
}

// confirmHarness is a member whose session is older than
// identity.FreshSession, and a colleague whose passkey the same browser
// holds, with the audit log recorded.
type confirmHarness struct {
	*harness
	log         *audittest.Recorder
	bob         identity.SignedIn
	bobKey      []byte
	carol       identity.SignedIn
	carolKey    []byte
	bobsBrowser context.Context
}

func newConfirmHarness(t *testing.T) *confirmHarness {
	t.Helper()
	log := &audittest.Recorder{}
	h := &confirmHarness{harness: newHarness(t, identity.WithAudit(log)), log: log}
	bobInvite, _ := h.Invitations.Bootstrap(context.Background(), "bob@example.org", identity.RoleMember)
	h.bob, h.bobKey = h.Register(bobInvite.Link, "Bob")
	carolInvite, _ := h.Invitations.Bootstrap(context.Background(), "carol@example.org", identity.RoleMember)
	h.carol, h.carolKey = h.Register(carolInvite.Link, "Carol")
	h.Advance(identity.FreshSession + time.Minute)
	h.bobsBrowser = h.As(h.bob.Token)
	return h
}

func TestConfirmingWithOnesOwnPasskeyMakesTheSessionFresh(t *testing.T) {
	h := newConfirmHarness(t)
	if _, err := h.Service.Kernel().RequireFreshSession(h.bobsBrowser); !errors.Is(err, identity.ErrSignInAgain) {
		t.Fatalf("the old session: %v, want ErrSignInAgain", err)
	}
	confirmed, err := h.ConfirmIn(h.bobsBrowser, h.bobKey, h.bob.User.Handle)
	if err != nil {
		t.Fatal(err)
	}
	if confirmed.User.ID != h.bob.User.ID || confirmed.Replaced.SessionID != h.bob.SessionID {
		t.Errorf("confirmed as %v replacing %v, want Bob's session replaced", confirmed.User.ID, confirmed.Replaced.SessionID)
	}
	if _, err := h.Service.Kernel().RequireFreshSession(h.As(confirmed.Token)); err != nil {
		t.Errorf("the confirmed session is not fresh: %v", err)
	}
}

// The browser also holds Carol's passkey: Bob's confirmation must not
// switch the session to her, so a retried change would run as Carol.
func TestConfirmingRefusesAnotherPersonsPasskey(t *testing.T) {
	h := newConfirmHarness(t)
	_, err := h.ConfirmIn(h.bobsBrowser, h.carolKey, h.carol.User.Handle)
	if !errors.Is(err, identity.ErrCeremonyFailed) {
		t.Fatalf("Carol's passkey: %v, want ErrCeremonyFailed", err)
	}
	if p, err := h.Service.Authenticate(context.Background(), h.bob.Token); err != nil || p.SessionID != h.bob.SessionID {
		t.Errorf("Bob's session after the refusal: %v, %v", p.SessionID, err)
	}
	failed := slices.ContainsFunc(h.log.Entries(), func(e audit.Entry) bool {
		return e.Action == audit.SessionSignInFailed && e.Outcome == audit.OutcomeFailure && e.Actor == h.bob.User.ID
	})
	if !failed {
		t.Errorf("no failed confirmation of Bob audited: %+v", h.log.Entries())
	}
}

func TestConfirmingNeedsASession(t *testing.T) {
	h := newConfirmHarness(t)
	if _, err := h.ConfirmIn(context.Background(), h.bobKey, h.bob.User.Handle); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("without a session: %v, want ErrUnauthenticated", err)
	}
}

// The session ends (signed out elsewhere) between the confirmation's
// start and its answer: the answer starts no session of its own.
func TestAConfirmationOfAnEndedSessionIsRefused(t *testing.T) {
	h := newConfirmHarness(t)
	start, err := h.Accounts.BeginLogin(h.bobsBrowser, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Store.RevokeSession(context.Background(), h.bob.SessionID, h.bob.User.ID, h.Now); err != nil {
		t.Fatal(err)
	}
	answer := identitytest.Answer{Challenge: identitytest.Challenge(start.Options), CredentialID: h.bobKey, Handle: h.bob.User.Handle}
	_, err = h.Accounts.FinishLogin(h.bobsBrowser, start.CeremonyID, answer.Encode(), "Safari on iPhone")
	if !errors.Is(err, identity.ErrCeremonyFailed) {
		t.Fatalf("after the session ended: %v, want ErrCeremonyFailed", err)
	}
	live, err := h.Store.SessionsOfUser(context.Background(), h.bob.User.ID, h.Now, time.Time{})
	if err != nil || len(live) != 0 {
		t.Errorf("Bob's live sessions %v (%v), want none", live, err)
	}
}

// disabling is an Authenticator during whose answer the account is
// disabled: after the sign-in read it, before it starts the session.
type disabling struct {
	*identitytest.Authenticator
	disable func(identity.User)
}

func (d disabling) FinishLogin(state, answer []byte, owner identity.PasskeyOwner) (identity.User, identity.Credential, error) {
	u, c, err := d.Authenticator.FinishLogin(state, answer, owner)
	d.disable(u)
	return u, c, err
}

// A sign-in that races the account's disabling leaves no session: it
// would sign in again once the account is enabled.
func TestASignInWhileTheAccountIsDisabledLeavesNoSession(t *testing.T) {
	h := newConfirmHarness(t)
	ctx := context.Background()
	admin := h.As(h.Admin().Token)
	disable := func(u identity.User) {
		if _, err := h.Accounts.DisableUser(admin, u.ID); err != nil {
			t.Error(err)
		}
	}
	service, err := identity.NewService(h.Store, h.Ceremonies, disabling{&identitytest.Authenticator{}, disable}, identitytest.Settings(),
		identity.WithClock(func() time.Time { return h.Now }))
	if err != nil {
		t.Fatal(err)
	}
	signIns := accounts.New(service, h.Store)
	start, err := signIns.BeginLogin(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	answer := identitytest.Answer{Challenge: identitytest.Challenge(start.Options), CredentialID: h.bobKey, Handle: h.bob.User.Handle}
	_, err = signIns.FinishLogin(ctx, start.CeremonyID, answer.Encode(), "Safari on iPhone")
	if !errors.Is(err, identity.ErrCeremonyFailed) {
		t.Errorf("signed in: %v, want ErrCeremonyFailed", err)
	}
	live, err := h.Store.SessionsOfUser(ctx, h.bob.User.ID, h.Now, time.Time{})
	if err != nil || len(live) != 0 {
		t.Errorf("Bob's live sessions %v (%v), want none", live, err)
	}
}
