// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package passkeys_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/keys"
	"github.com/data-insights-ai/aiyori/internal/identity/passkeys"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/identity/waysin"
)

type harness struct {
	*identitytest.Stack
	log      *audittest.Recorder
	passkeys *passkeys.Service
	admin    *identity.SignedIn
	// provider is the provider h.link links to, added on first use.
	provider uuid.UUID
}

func newHarness(t *testing.T) *harness {
	log := &audittest.Recorder{}
	s := identitytest.NewStack(t, identity.WithAudit(log))
	return &harness{Stack: s, log: log, passkeys: passkeys.New(s.Service, s.Store)}
}

// second adds a passkey, as a recovery invitation would, and returns it.
func (h *harness) second(userID uuid.UUID, name string) identity.Passkey {
	h.T.Helper()
	p := identity.Passkey{ID: uuid.New(), UserID: userID, Credential: identity.Credential{ID: []byte(name), Data: []byte("{}")}, Name: name, CreatedAt: h.Now}
	if err := h.Store.InsertPasskey(context.Background(), p); err != nil {
		h.T.Fatal(err)
	}
	return p
}

// issuer is the provider's that h.link links to.
const issuer = "https://id.example.org"

// link links the account to the provider of issuer, which it adds first.
func (h *harness) link(userID uuid.UUID) identity.SignOnLink {
	h.T.Helper()
	if h.provider == (uuid.UUID{}) {
		p := signon.SignOnProvider{ID: uuid.New(), Name: "Example", Kind: signon.KindOIDC, Issuer: issuer, ClientID: "aiyori", CreatedAt: h.Now, UpdatedAt: h.Now}
		if err := h.Store.InsertSignOnProvider(context.Background(), p); err != nil {
			h.T.Fatal(err)
		}
		h.provider = p.ID
	}
	return h.linkTo(userID, h.provider)
}

// orphan links the account to a provider that does not exist, as one
// whose provider went another way.
func (h *harness) orphan(userID uuid.UUID) identity.SignOnLink {
	h.T.Helper()
	return h.linkTo(userID, uuid.New())
}

func (h *harness) linkTo(userID, providerID uuid.UUID) identity.SignOnLink {
	h.T.Helper()
	l := identity.SignOnLink{ID: uuid.New(), UserID: userID, ProviderID: providerID, Issuer: issuer, Subject: userID.String(), CreatedAt: h.Now}
	if err := h.Store.InsertSignOnLink(context.Background(), l); err != nil {
		h.T.Fatal(err)
	}
	return l
}

// adminOnce is the first admin, registered on first use.
func (h *harness) adminOnce() identity.SignedIn {
	if h.admin == nil {
		a := h.Admin()
		h.admin = &a
	}
	return *h.admin
}

func (h *harness) only(ctx context.Context) identity.Passkey {
	h.T.Helper()
	mine, err := h.passkeys.Mine(ctx)
	if err != nil || len(mine) == 0 {
		h.T.Fatalf("passkeys: %v, %v", mine, err)
	}
	return mine[0]
}

// A lost phone: its passkey goes, and so does the session it signed in;
// the other passkey and its session stay.
func TestAPersonRemovesALostPasskeyAndItsSessions(t *testing.T) {
	h := newHarness(t)
	bob := h.Member()
	asBob := h.As(bob.Token)
	phone := h.only(asBob)
	laptop := h.second(bob.User.ID, "Laptop")
	other, err := h.Login(laptop.Credential.ID, bob.User.Handle)
	if err != nil {
		t.Fatal(err)
	}
	before := len(h.Store.Events())
	if err := h.passkeys.RemoveMine(asBob, phone.ID); err != nil {
		t.Fatal(err)
	}
	mine, err := h.passkeys.Mine(h.As(other.Token))
	if err != nil || len(mine) != 1 || mine[0].ID != laptop.ID {
		t.Errorf("left: %+v, %v; want the laptop's", mine, err)
	}
	if s, _ := h.Store.SessionByID(t.Context(), bob.SessionID); !s.Revoked {
		t.Error("the phone's session outlived its passkey")
	}
	if s, _ := h.Store.SessionByID(t.Context(), other.SessionID); s.Revoked {
		t.Error("the laptop's session ended too")
	}
	var types []identity.EventType
	for _, e := range h.Store.Events()[before:] {
		types = append(types, e.Type)
	}
	if len(types) != 2 || types[0] != identity.SessionEnded || types[1] != identity.PasskeyRemoved {
		t.Errorf("events %v, want session.ended and passkey.removed", types)
	}
	e := h.log.Last(t)
	if e.Action != audit.PasskeyRemoved || e.Actor != bob.User.ID || e.Target != identity.UserTarget(bob.User.ID) ||
		e.Details["passkey"] != phone.ID.String() || e.Details["sessions"] != bob.SessionID.String() {
		t.Errorf("audit %+v", e)
	}
}

// Without single sign-on the last passkey is the only way in.
func TestTheLastPasskeyStaysWithoutSingleSignOn(t *testing.T) {
	h := newHarness(t)
	bob := h.Member()
	asBob := h.As(bob.Token)
	phone := h.only(asBob)
	if err := h.passkeys.RemoveMine(asBob, phone.ID); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("removing the last passkey: %v, want a conflict", err)
	}
	h.link(bob.User.ID)
	if err := h.passkeys.RemoveMine(asBob, phone.ID); err != nil {
		t.Errorf("with a sign-on link the last passkey may go: %v", err)
	}
}

func TestOnlyTheOwnerOrAnAdminRemovesAPasskey(t *testing.T) {
	h := newHarness(t)
	admin := h.Admin()
	asAdmin := h.As(admin.Token)
	adminsPasskey := h.only(asAdmin)
	h.second(admin.User.ID, "Spare")
	invite, err := h.Invitations.Invite(asAdmin, "carol@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	carol, _ := h.Register(invite.Link, "Carol")
	asCarol := h.As(carol.Token)
	carolsPasskey := h.only(asCarol)
	spare := h.second(carol.User.ID, "Spare")

	if err := h.passkeys.RemoveMine(asCarol, adminsPasskey.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("removing someone else's passkey as one's own: %v", err)
	}
	if err := h.passkeys.Remove(asCarol, admin.User.ID, adminsPasskey.ID); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a member removing an admin's passkey: %v", err)
	}
	if _, err := h.passkeys.Of(asCarol, admin.User.ID); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a member listing an admin's passkeys: %v", err)
	}
	ops := identity.NewAPIKey{Name: "ops", Scopes: []string{identity.ScopeIdentityWrite, identity.ScopeIdentityAdminWrite}}
	issued, err := keys.New(h.Service, h.Store).CreateMyAPIKey(asAdmin, ops)
	if err != nil {
		t.Fatal(err)
	}
	asKey, err := h.AsKeyIn(issued.Token, identity.ScopeIdentityWrite)
	if err != nil {
		t.Fatal(err)
	}
	other, _ := h.Register(mustInvite(t, h, asAdmin, "dora@example.org", identity.RoleAdmin), "Dora")
	h.second(other.User.ID, "Spare")
	if err := h.passkeys.Remove(asKey, other.User.ID, h.only(h.As(other.Token)).ID); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("an admin key removing another admin's passkey: %v", err)
	}
	if err := h.passkeys.Remove(asKey, carol.User.ID, spare.ID); err != nil {
		t.Errorf("an admin key removing a member's passkey: %v", err)
	}
	if err := h.passkeys.Remove(asAdmin, carol.User.ID, carolsPasskey.ID); !errors.Is(err, identity.ErrConflict) {
		t.Errorf("an admin removing a person's last passkey: %v", err)
	}
	e := h.log.Last(t)
	if e.Action != audit.PasskeyRemoved || e.Actor != admin.User.ID || e.KeyID != issued.Key.ID || e.Target != identity.UserTarget(carol.User.ID) {
		t.Errorf("audit %+v, want the admin's key on Carol", e)
	}
	if _, err := h.passkeys.Of(asAdmin, uuid.New()); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("listing an unknown person's passkeys: %v", err)
	}
}

func mustInvite(t *testing.T, h *harness, ctx context.Context, email string, role identity.Role) string {
	t.Helper()
	invite, err := h.Invitations.Invite(ctx, email, role)
	if err != nil {
		t.Fatal(err)
	}
	return invite.Link
}

// A passkey and a link are both ways in: whichever goes first, the other
// is then the last and stays, on both paths.
func TestRemovingAPasskeyOrALinkKeepsTheLastWayIn(t *testing.T) {
	h := newHarness(t)
	signOns := signon.New(h.Service, h.Store)
	for _, passkeyFirst := range []bool{true, false} {
		invite := mustInvite(t, h, h.As(h.adminOnce().Token), uuid.New().String()+"@example.org", identity.RoleMember)
		person, _ := h.Register(invite, "Erin")
		as := h.As(person.Token)
		passkey := h.only(as)
		link := h.link(person.User.ID)
		removePasskey := func() error { return h.passkeys.RemoveMine(as, passkey.ID) }
		unlink := func() error { return signOns.Unlink(as, link.ID) }
		first, then := removePasskey, unlink
		if !passkeyFirst {
			first, then = unlink, removePasskey
		}
		if err := first(); err != nil {
			t.Fatalf("passkey first %v: the first removal: %v", passkeyFirst, err)
		}
		if err := then(); !errors.Is(err, identity.ErrConflict) {
			t.Errorf("passkey first %v: removing the last way in: %v, want a conflict", passkeyFirst, err)
		}
	}
}

// A link whose provider was removed signs nobody in: it keeps no passkey
// in place, and it may go itself.
func TestALinkWithoutAProviderIsNoWayIn(t *testing.T) {
	h := newHarness(t)
	bob := h.Member()
	asBob := h.As(bob.Token)
	orphan := h.orphan(bob.User.ID)
	if err := h.passkeys.RemoveMine(asBob, h.only(asBob).ID); !errors.Is(err, identity.ErrConflict) {
		t.Errorf("removing the last passkey beside an orphaned link: %v, want a conflict", err)
	}
	if err := signon.New(h.Service, h.Store).Unlink(asBob, orphan.ID); err != nil {
		t.Errorf("unlinking an orphaned link: %v", err)
	}
}

// Under "SSO only" the last emergency account with a passkey keeps it,
// even with a link beside it: a broken provider would lock everyone out.
func TestUnderSSOOnlyTheLastEmergencyPasskeyStays(t *testing.T) {
	h := newHarness(t)
	ada := h.adminOnce()
	asAda := h.As(ada.Token)
	h.link(ada.User.ID)
	if err := h.Store.SetEmergencyAccounts(t.Context(), []uuid.UUID{ada.User.ID}, h.Now); err != nil {
		t.Fatal(err)
	}
	if err := h.Store.UpdateSignOnRules(t.Context(), identity.SignOnRules{SSOOnly: true}); err != nil {
		t.Fatal(err)
	}
	passkey := h.only(asAda)
	if err := h.passkeys.RemoveMine(asAda, passkey.ID); !errors.Is(err, waysin.ErrNoEmergencyAccess) {
		t.Fatalf("removing the last emergency passkey under SSO only: %v", err)
	}
	if mine, _ := h.passkeys.Mine(asAda); len(mine) != 1 {
		t.Errorf("the refused removal left %d passkeys", len(mine))
	}
	spare := h.second(ada.User.ID, "Spare")
	if err := h.passkeys.RemoveMine(asAda, spare.ID); err != nil {
		t.Errorf("removing a spare while another stays: %v", err)
	}
}

// Lock first, then decide: the passkey (as a sign-in with it locks it
// first), the admins (which turning "SSO only" on locks before its check)
// and the account are held before the rules are read.
func TestARemovalLocksBeforeItReadsTheRules(t *testing.T) {
	h := newHarness(t)
	ada := h.adminOnce()
	asAda := h.As(ada.Token)
	spare := h.second(ada.User.ID, "Spare")
	var calls []string
	h.Store.TraceLocks(func(call string) { calls = append(calls, call) })
	if err := h.passkeys.RemoveMine(asAda, spare.ID); err != nil {
		t.Fatal(err)
	}
	want := []string{"LockPasskey", "LockAdmins", "LockUser", "LockAdmins", "SignOnRules"}
	if len(calls) < len(want) || !slices.Equal(calls[:len(want)], want) {
		t.Errorf("calls %v, want %v first", calls, want)
	}
}
