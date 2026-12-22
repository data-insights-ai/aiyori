// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package provisioning_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/emergency"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/keys"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/identity/provisioning"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/identity/signon/signontest"
)

type harness struct {
	*identitytest.Stack
	log      *audittest.Recorder
	flow     *signontest.SignOnFlow
	signOns  *signon.Service
	scim     *provisioning.Service
	provider signon.SignOnProvider
	admin    context.Context
	// conn is the provider's connection, asConn a request with its key.
	conn   provisioning.Connected
	asConn context.Context
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	log := &audittest.Recorder{}
	flow := &signontest.SignOnFlow{}
	s := identitytest.NewStack(t, identity.WithAudit(log))
	h := &harness{Stack: s, log: log, flow: flow, scim: provisioning.New(s.Service, s.Store),
		signOns: signon.New(s.Service, s.Store, signon.WithFlow(flow, signontest.Secrets{}))}
	h.admin = s.As(s.Admin().Token)
	p, err := h.signOns.CreateSignOnProvider(h.admin, signon.SignOnProviderChange{
		Name: new("Okta"), Issuer: new("https://example.okta.com"), ClientID: new("aiyori"), ClientSecret: new("s3cret"),
	})
	if err != nil {
		t.Fatal(err)
	}
	h.provider = p
	if h.conn, err = h.scim.Connect(h.admin, p.ID); err != nil {
		t.Fatal(err)
	}
	h.asConn = h.key(h.conn.Token)
	return h
}

func (h *harness) key(token string) context.Context {
	h.T.Helper()
	ctx, err := h.AsKey(token)
	if err != nil {
		h.T.Fatal(err)
	}
	return ctx
}

func (h *harness) create(a provisioning.Account) provisioning.Provisioned {
	h.T.Helper()
	p, err := h.scim.CreateUser(h.asConn, a)
	if err != nil {
		h.T.Fatal(err)
	}
	return p
}

var dana = provisioning.Account{ExternalID: "00u1", Email: "Dana@Example.org", DisplayName: "Dana Doe", Active: true}

// signOn signs in through the provider as subject.
func (h *harness) signOn(subject string) (signon.SignOnOutcome, error) {
	h.T.Helper()
	h.flow.Person = signon.SignOnAnswer{Subject: subject, Email: "dana@example.org", EmailVerified: true}
	if _, err := h.signOns.StartSignOn(context.Background(), nil, h.provider.ID, signon.SignOnStart{}); err != nil {
		return signon.SignOnOutcome{}, err
	}
	return h.signOns.FinishSignOn(context.Background(), nil, "Firefox")
}

func TestOnlyTheConnectionsKeyProvisions(t *testing.T) {
	h := newHarness(t)
	if _, _, err := h.scim.Users(h.admin, provisioning.UserQuery{Limit: 10}); !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("an admin's session provisioned: %v", err)
	}
	scim := []string{identity.ScopeScimRead, identity.ScopeScimWrite}
	_, err := keys.New(h.Service, h.Store).CreateMyAPIKey(h.admin, identity.NewAPIKey{Name: "mine", Scopes: scim})
	if !errors.Is(err, identity.ErrInvalidInput) {
		t.Fatalf("an admin's own key with the SCIM scopes: %v", err)
	}
	admin, _ := identity.PrincipalFrom(h.admin)
	other := identity.WithPrincipal(context.Background(), identity.Principal{UserID: admin.UserID, Role: admin.Role, KeyID: uuid.NewV7(), Scopes: scim})
	if _, err := h.scim.CreateUser(other, dana); !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("a key of another account provisioned: %v", err)
	}
	if _, err := h.scim.Connect(h.admin, h.provider.ID); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("a second connection: %v", err)
	}
	if _, _, err := h.scim.Users(h.asConn, provisioning.UserQuery{Limit: 10}); err != nil {
		t.Fatalf("the connection's key: %v", err)
	}
	list, err := h.scim.Connections(h.admin)
	if err != nil || len(list) != 1 || list[0].ProviderName != "Okta" || list[0].KeyExpiresAt == nil {
		t.Fatalf("connections: %+v, %v", list, err)
	}
}

func TestAProvisionedPersonSignsInWithoutAnInvitation(t *testing.T) {
	h := newHarness(t)
	invite, err := h.Invitations.Invite(h.admin, "dana@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	p := h.create(dana)
	if p.User.Email != "dana@example.org" || p.User.Role != identity.RoleMember || !p.Active() || p.Managed.ExternalID != "00u1" {
		t.Fatalf("created: %+v", p)
	}
	if i, err := h.Store.InviteByID(context.Background(), invite.Invite.ID); err != nil || i.UsableAt(h.Now) {
		t.Fatalf("the pending invitation was not revoked: %+v, %v", i, err)
	}
	out, err := h.signOn("00u1")
	if err != nil || out.SignedIn == nil || out.SignedIn.User.ID != p.User.ID {
		t.Fatalf("sign-in: %+v, %v", out, err)
	}
	if last := h.entry(audit.ScimUserCreated); last.Actor != h.conn.AccountID || last.Target != identity.UserTarget(p.User.ID) {
		t.Fatalf("audit: %+v", last)
	}
	found, total, err := h.scim.Users(h.asConn, provisioning.UserQuery{Email: "DANA@example.org", Limit: 10})
	if err != nil || total != 1 || found[0].User.ID != p.User.ID {
		t.Fatalf("filter by userName: %+v %d, %v", found, total, err)
	}
}

func (h *harness) entry(action audit.Action) audit.Entry {
	h.T.Helper()
	entries := h.log.Entries()
	for _, e := range slices.Backward(entries) {
		if e.Action == action {
			return e
		}
	}
	h.T.Fatalf("no %s in %+v", action, entries)
	return audit.Entry{}
}

// A provider's name is cleaned, never refused: it must not stop the
// provider from disabling the account.
func TestAProviderNameWithHiddenCharactersIsCleaned(t *testing.T) {
	h := newHarness(t)
	spoof := dana
	spoof.DisplayName = "Dana\u202eeoD\u200b"
	p, err := h.scim.CreateUser(h.asConn, spoof)
	if err != nil || p.User.DisplayName != "DanaeoD" {
		t.Fatalf("created: %+v, %v", p.User, err)
	}
	blank := dana
	blank.ExternalID, blank.Email, blank.DisplayName = "00u9", "erin@example.org", "\u3164\u200b"
	if p, err := h.scim.CreateUser(h.asConn, blank); err != nil || p.User.DisplayName != "erin" {
		t.Fatalf("nothing visible: %+v, %v", p.User, err)
	}
	// A name stored before the check, which a PATCH sends back unchanged.
	if err := h.Store.SetDisplayName(t.Context(), p.User.ID, spoof.DisplayName); err != nil {
		t.Fatal(err)
	}
	spoof.Active = false
	off, err := h.scim.UpdateUser(h.asConn, p.User.ID, spoof)
	if err != nil || !off.User.Disabled || off.User.DisplayName != "DanaeoD" {
		t.Fatalf("disable: %+v, %v", off.User, err)
	}
}

func TestAnExistingAccountIsAdoptedNeverTakenByItsAddress(t *testing.T) {
	h := newHarness(t)
	bob := h.Member()
	_, err := h.scim.CreateUser(h.asConn, provisioning.Account{ExternalID: "00u2", Email: bob.User.Email, Active: true})
	if !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("an existing account was provisioned: %v", err)
	}
	if _, err := h.scim.Adopt(h.key(h.conn.Token), h.provider.ID, bob.User.ID, "00u2"); !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("a key adopted: %v", err)
	}
	p, err := h.scim.Adopt(h.admin, h.provider.ID, bob.User.ID, "00u2")
	if err != nil || p.Managed.ExternalID != "00u2" {
		t.Fatalf("adopt: %+v, %v", p, err)
	}
	if _, err := h.scim.User(h.asConn, bob.User.ID); err != nil {
		t.Fatalf("the provider finds the adopted account: %v", err)
	}
	if _, err := h.People.UpdateProfile(h.As(bob.Token), people.ProfileChange{DisplayName: new("Bobby")}); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("a managed name changed by hand: %v", err)
	}
	_, err = h.People.UpdatePerson(h.admin, bob.User.ID, people.AdminChange{DisplayName: new("Bobby")})
	if !errors.Is(err, identity.ErrConflict) || !strings.Contains(err.Error(), "Okta manages the name") {
		t.Fatalf("an admin changes a managed name: %v", err)
	}
	if person, _ := h.People.Profile(h.As(bob.Token), bob.User.ID); person.ManagedBy != "Okta" {
		t.Fatalf("the profile is not marked managed: %+v", person.User)
	}
}

func TestActiveFalseDisablesAndOnlyTheProviderEnablesAgain(t *testing.T) {
	h := newHarness(t)
	p := h.create(dana)
	out, err := h.signOn("00u1")
	if err != nil {
		t.Fatal(err)
	}
	off := dana
	off.Active = false
	if p, err = h.scim.UpdateUser(h.asConn, p.User.ID, off); err != nil || p.Active() || !p.Managed.DisabledByProvider {
		t.Fatalf("deactivate: %+v, %v", p, err)
	}
	if _, err := h.Service.Authenticate(context.Background(), out.SignedIn.Token); err == nil {
		t.Fatal("the session outlived the deactivation")
	}
	if p, err = h.scim.UpdateUser(h.asConn, p.User.ID, dana); err != nil || !p.Active() {
		t.Fatalf("activate: %+v, %v", p, err)
	}
	if _, err := h.Accounts.DisableUser(h.admin, p.User.ID); err != nil {
		t.Fatal(err)
	}
	if p, err = h.scim.UpdateUser(h.asConn, p.User.ID, dana); err != nil || p.Active() {
		t.Fatalf("an admin's disabling was undone: %+v, %v", p, err)
	}
	// The provider disables, an admin enables and disables again by hand:
	// the last decision is the admin's, which the provider does not undo.
	if _, err := h.Accounts.EnableUser(h.admin, p.User.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = h.scim.UpdateUser(h.asConn, p.User.ID, off); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Accounts.EnableUser(h.admin, p.User.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Accounts.DisableUser(h.admin, p.User.ID); err != nil {
		t.Fatal(err)
	}
	if p, err = h.scim.UpdateUser(h.asConn, p.User.ID, dana); err != nil || p.Active() {
		t.Fatalf("an admin's disabling after the provider's was undone: %+v, %v", p, err)
	}
	h.entry(audit.ScimUserDeactivated)
}

func TestAChangeRenamesAndRelinks(t *testing.T) {
	h := newHarness(t)
	p := h.create(dana)
	changed := provisioning.Account{ExternalID: "00u9", Email: "dana.doe@example.org", DisplayName: "Dana D.", Active: true}
	p, err := h.scim.UpdateUser(h.asConn, p.User.ID, changed)
	if err != nil || p.User.Email != "dana.doe@example.org" || p.User.DisplayName != "Dana D." || p.Managed.ExternalID != "00u9" {
		t.Fatalf("change: %+v, %v", p, err)
	}
	if e := h.entry(audit.ScimUserUpdated); e.Details["fields"] != "externalId,userName,displayName" {
		t.Fatalf("audit: %+v", e)
	}
	if out, err := h.signOn("00u9"); err != nil || out.SignedIn.User.ID != p.User.ID {
		t.Fatalf("sign-in by the new id: %+v, %v", out, err)
	}
	h.Member()
	clash := changed
	clash.Email = "bob@example.org"
	if _, err := h.scim.UpdateUser(h.asConn, p.User.ID, clash); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("another account's address: %v", err)
	}
}

func TestDeleteDisablesAndACreateBringsTheAccountBack(t *testing.T) {
	h := newHarness(t)
	p := h.create(dana)
	if err := h.scim.RemoveUser(h.asConn, p.User.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.scim.User(h.asConn, p.User.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("a removed account is found: %v", err)
	}
	if _, err := h.signOn("00u1"); !errors.Is(err, identity.ErrSignOnRefused) {
		t.Fatalf("a removed account signed in: %v", err)
	}
	back := h.create(dana)
	if back.User.ID != p.User.ID || !back.Active() {
		t.Fatalf("not brought back: %+v", back)
	}
}

// managedAdmin is Bob, adopted under "00u-bob" as a member and made an
// admin since: the only way to an admin a provider manages.
func (h *harness) managedAdmin() identity.SignedIn {
	h.T.Helper()
	bob := h.Member()
	if _, err := h.scim.Adopt(h.admin, h.provider.ID, bob.User.ID, "00u-bob"); err != nil {
		h.T.Fatal(err)
	}
	if _, err := h.Accounts.SetRole(h.admin, bob.User.ID, identity.RoleAdmin); err != nil {
		h.T.Fatal(err)
	}
	return bob
}

func TestAnEmergencyAccountIsRefusedUnderSSOOnly(t *testing.T) {
	h := newHarness(t)
	bob := h.managedAdmin()
	if _, err := emergency.New(h.Service, h.Store).Set(h.admin, []uuid.UUID{bob.User.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.signOns.UpdateSignOnRules(h.admin, identity.SignOnRules{SSOOnly: true}); err != nil {
		t.Fatal(err)
	}
	off := provisioning.Account{ExternalID: "00u-bob", Email: bob.User.Email, Active: false}
	if _, err := h.scim.UpdateUser(h.asConn, bob.User.ID, off); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("the emergency account was deactivated: %v", err)
	}
}

func TestADeactivationTakesTheLocksInTheWrittenOrder(t *testing.T) {
	h := newHarness(t)
	p := h.create(dana)
	var calls []string
	h.Store.TraceLocks(func(call string) { calls = append(calls, call) })
	off := dana
	off.Active = false
	if _, err := h.scim.UpdateUser(h.asConn, p.User.ID, off); err != nil {
		t.Fatal(err)
	}
	h.Store.TraceLocks(func(string) {})
	want := []string{"ShareSignOnRules", "LockAdmins", "LockUser"}
	if got := calls[:min(len(want), len(calls))]; !slices.Equal(got, want) {
		t.Fatalf("locks %v, want %v first", calls, want)
	}
}

func TestTheLastAdminStaysWhenTheProviderDeactivates(t *testing.T) {
	h := newHarness(t)
	bob := h.managedAdmin()
	if _, err := h.Accounts.DisableUser(h.As(bob.Token), h.Admin().User.ID); err != nil {
		t.Fatal(err)
	}
	off := provisioning.Account{ExternalID: "00u-bob", Email: bob.User.Email, Active: false}
	if _, err := h.scim.UpdateUser(h.asConn, bob.User.ID, off); !errors.Is(err, identity.ErrInvalidInput) {
		t.Fatalf("the last admin was deactivated: %v", err)
	}
}

func TestRotatingAndDisconnectingEndTheOldKey(t *testing.T) {
	h := newHarness(t)
	rotated, err := h.scim.RotateToken(h.admin, h.provider.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.AsKey(h.conn.Token); err == nil {
		t.Fatal("the old key still works")
	}
	asNew := h.key(rotated.Token)
	if _, err := h.scim.CreateUser(asNew, dana); err != nil {
		t.Fatal(err)
	}
	if err := h.scim.Synced(asNew, "409 userName"); err != nil {
		t.Fatal(err)
	}
	list, _ := h.scim.Connections(h.admin)
	if list[0].LastSyncAt == nil || list[0].LastError != "409 userName" {
		t.Fatalf("state: %+v", list[0])
	}
	if err := h.scim.Disconnect(h.admin, h.provider.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.AsKey(rotated.Token); err == nil {
		t.Fatal("the key outlived its connection")
	}
}

func TestDeletingTheProviderTakesItsProvisioning(t *testing.T) {
	h := newHarness(t)
	p := h.create(dana)
	if err := h.signOns.DeleteSignOnProvider(h.admin, h.provider.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.AsKey(h.conn.Token); err == nil {
		t.Fatal("the connection's key outlived its provider")
	}
	if person, err := h.People.Profile(h.admin, p.User.ID); err != nil || person.ManagedBy != "" {
		t.Fatalf("still managed: %+v, %v", person.User, err)
	}
}

// The admins' list of service accounts marks the connection's, naming
// its provider, so the page shows its keys as the connection's.
func TestTheConnectionsServiceAccountIsMarkedInTheList(t *testing.T) {
	h := newHarness(t)
	page, err := h.People.Users(h.admin, people.UserQuery{Kinds: []identity.Kind{identity.KindService}, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	marked := 0
	for _, u := range page.Items {
		if u.Provisions != nil {
			marked++
			if u.ID != h.conn.AccountID || u.Provisions.ID != h.provider.ID || u.Provisions.Name != "Okta" {
				t.Errorf("marked %+v as %+v", u, u.Provisions)
			}
		}
	}
	if marked != 1 {
		t.Errorf("%d accounts marked, want the connection's", marked)
	}
}

// A provider's title is cleaned as its names are, never refused; one with
// nothing visible clears the title.
func TestAProviderTitleWithHiddenCharactersIsCleaned(t *testing.T) {
	h := newHarness(t)
	withTitle := dana
	withTitle.Title = new("Site\u202e lead\u200b\U000E0041")
	p := h.create(withTitle)
	if !p.Managed.TitleManaged || p.Title != "Site lead" {
		t.Fatalf("created: %+v", p)
	}
	withTitle.Title = new("\u200b\U000E0041\u202e")
	withTitle.Active = false
	p, err := h.scim.UpdateUser(h.asConn, p.User.ID, withTitle)
	if err != nil || !p.User.Disabled || p.Managed.TitleManaged || p.Title != "" {
		t.Fatalf("nothing visible: %+v, %v", p, err)
	}
}

func TestAMappedTitleIsTheProvidersUntilItStopsSendingOne(t *testing.T) {
	h := newHarness(t)
	withTitle := dana
	withTitle.Title = new("  Site   lead ")
	p := h.create(withTitle)
	if !p.Managed.TitleManaged || p.Title != "Site lead" {
		t.Fatalf("created: %+v", p)
	}
	profiles := people.New(h.Service, h.Store)
	dana := asPerson(p.User.ID)
	if _, err := profiles.UpdateProfile(dana, peopleChange("Boss")); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("the person changes a managed title: %v", err)
	}
	if _, err := profiles.UpdatePerson(h.admin, p.User.ID, people.AdminChange{Title: new("Boss")}); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("an admin changes a managed title: %v", err)
	}
	withTitle.Title = new("Head of sites")
	if p, err := h.scim.UpdateUser(h.asConn, p.User.ID, withTitle); err != nil || p.Title != "Head of sites" {
		t.Fatalf("a new title: %+v, %v", p, err)
	}
	if e := h.entry(audit.ScimUserUpdated); e.Details["fields"] != "title" {
		t.Fatalf("audit: %+v", e)
	}
	p, err := h.scim.UpdateUser(h.asConn, p.User.ID, provisioning.Account{ExternalID: "00u1", Email: "dana@example.org", DisplayName: "Dana Doe", Active: true})
	if err != nil || p.Managed.TitleManaged || p.Title != "" {
		t.Fatalf("no title any more: %+v, %v", p, err)
	}
	if got, err := profiles.UpdateProfile(dana, peopleChange("Boss")); err != nil || got.Title != "Boss" {
		t.Fatalf("the person's own title again: %+v, %v", got, err)
	}
}

func TestAProviderThatSendsNoTitleLeavesItToThePerson(t *testing.T) {
	h := newHarness(t)
	p := h.create(dana)
	profiles := people.New(h.Service, h.Store)
	if _, err := profiles.UpdateProfile(asPerson(p.User.ID), peopleChange("Site lead")); err != nil {
		t.Fatal(err)
	}
	if p, err := h.scim.UpdateUser(h.asConn, p.User.ID, dana); err != nil || p.Managed.TitleManaged {
		t.Fatalf("sync: %+v, %v", p, err)
	}
	got, err := profiles.Profile(h.admin, p.User.ID)
	if err != nil || got.Title != "Site lead" || got.TitleManaged {
		t.Fatalf("title: %+v, %v", got, err)
	}
}

func peopleChange(title string) people.ProfileChange { return people.ProfileChange{Title: &title} }

// asPerson is a session of a provisioned member, who signs in through the
// provider.
func asPerson(id uuid.UUID) context.Context {
	return identity.WithPrincipal(context.Background(), identity.Principal{UserID: id, Role: identity.RoleMember, SessionID: uuid.New()})
}

// The connection's account is named after a long non-Latin provider by
// characters, never ending on a stranded joiner or virama.
func TestTheConnectionsAccountNameIsCutByCharacters(t *testing.T) {
	h := newHarness(t)
	long := strings.Repeat("\u0915\u094d\u0937", 32) // a letter, a virama, a letter
	p, err := h.signOns.CreateSignOnProvider(h.admin, signon.SignOnProviderChange{
		Name: new(long), Issuer: new("https://other.example"), ClientID: new("aiyori"), ClientSecret: new("s3cret"),
	})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := h.scim.Connect(h.admin, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	u, err := h.Store.UserByID(t.Context(), conn.AccountID)
	if err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(u.DisplayName)); n != 100 {
		t.Errorf("name of %d characters, want 100", n)
	}
	if identity.Unprintable(u.DisplayName) {
		t.Errorf("name %q is one no account may have", u.DisplayName)
	}
}

// A provider's token must not move an admin's link to a subject it
// chose: the next SSO sign-in as that subject would be the admin. Nor
// does an admin's adoption give an admin or a compliance account a link.
// Another account's sessions and keys end with the link they came from,
// and the person is told of the new one.
func TestANewExternalIDEndsAccessAndNeverMovesAnAdmin(t *testing.T) {
	h := newHarness(t)
	bob := h.managedAdmin()
	moved := provisioning.Account{ExternalID: "00u-mine", Email: bob.User.Email, DisplayName: bob.User.DisplayName, Active: true}
	if _, err := h.scim.UpdateUser(h.asConn, bob.User.ID, moved); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("an admin's link moved: %v", err)
	}
	if _, err := h.scim.Adopt(h.admin, h.provider.ID, bob.User.ID, "00u-bob2"); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("an admin's link moved by an adoption: %v", err)
	}
	if _, err := h.Accounts.SetRole(h.admin, bob.User.ID, identity.RoleMember); err != nil {
		t.Fatal(err)
	}
	if p, err := h.scim.Adopt(h.admin, h.provider.ID, bob.User.ID, "00u-bob2"); err != nil || p.Managed.ExternalID != "00u-bob2" {
		t.Fatalf("a member re-adopted: %+v, %v", p, err)
	}
	if _, err := h.Service.Authenticate(context.Background(), bob.Token); err == nil {
		t.Fatal("the session outlived the adoption under a new id")
	}
	if e := h.entry(audit.ScimUserRelinked); e.Details["previous"] != "00u-bob" || e.Details["externalId"] != "00u-bob2" {
		t.Fatalf("audit: %+v", e)
	}
	p := h.create(dana)
	if got := h.Store.Notices(p.User.ID); len(got) != 0 {
		t.Fatalf("a new account's own link was announced: %+v", got)
	}
	out, err := h.signOn("00u1")
	if err != nil {
		t.Fatal(err)
	}
	moved = dana
	moved.ExternalID = "00u2"
	if _, err := h.scim.UpdateUser(h.asConn, p.User.ID, moved); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Service.Authenticate(context.Background(), out.SignedIn.Token); err == nil {
		t.Fatal("the session outlived the relink")
	}
	if e := h.entry(audit.ScimUserRelinked); e.Details["previous"] != "00u1" || e.Details["externalId"] != "00u2" {
		t.Fatalf("audit: %+v", e)
	}
}

// linked counts the notices of a new sign-on link the person got.
func (h *harness) linked(id uuid.UUID) int {
	n := 0
	for _, notice := range h.Store.Notices(id) {
		if notice.Kind == identity.NoticeSignOnLinked && notice.Name == "Okta" {
			n++
		}
	}
	return n
}

// Every new way in is mailed to the person: an adoption's link, a
// re-adoption's under a new id, and one the provider moves; adopting again
// under the id the account has is none. Without a mail server the audit
// log says the person was not told.
func TestEveryLinkProvisioningMakesIsAnnounced(t *testing.T) {
	h := newHarness(t)
	bob := h.Member()
	for i, step := range []struct {
		external string
		notices  int
	}{{"00u2", 1}, {"00u2", 1}, {"00u3", 2}} {
		if _, err := h.scim.Adopt(h.admin, h.provider.ID, bob.User.ID, step.external); err != nil {
			t.Fatal(err)
		}
		if got := h.linked(bob.User.ID); got != step.notices {
			t.Errorf("adoption %d as %s: %d notices, want %d", i, step.external, got, step.notices)
		}
	}
	moved := provisioning.Account{ExternalID: "00u4", Email: bob.User.Email, DisplayName: bob.User.DisplayName, Active: true}
	if _, err := h.scim.UpdateUser(h.asConn, bob.User.ID, moved); err != nil {
		t.Fatal(err)
	}
	if got := h.linked(bob.User.ID); got != 3 {
		t.Errorf("after the provider moved the link: %d notices, want 3", got)
	}
	h.Service.SetAccountMail(nil)
	if _, err := h.scim.Adopt(h.admin, h.provider.ID, bob.User.ID, "00u5"); err != nil {
		t.Fatal(err)
	}
	if e := h.entry(audit.AccountMailFailed); e.Target != identity.UserTarget(bob.User.ID) || e.Details["mail"] != string(identity.NoticeSignOnLinked) {
		t.Errorf("audit %+v, want the notice no server sends", e)
	}
}

// Whoever holds the subject at the provider signs in as the adopted
// account, so an admin hands over no admin's and no compliance account, as
// they recover none.
func TestAnAdminOrComplianceAccountIsNotAdopted(t *testing.T) {
	h := newHarness(t)
	invited, err := h.Invitations.Invite(h.admin, "carla@example.org", identity.RoleCompliance)
	if err != nil {
		t.Fatal(err)
	}
	carla, _ := h.Register(invited.Link, "Carla")
	for name, id := range map[string]uuid.UUID{"a compliance account": carla.User.ID, "an admin": h.Admin().User.ID} {
		if _, err := h.scim.Adopt(h.admin, h.provider.ID, id, "the-admins-own-subject"); !errors.Is(err, identity.ErrConflict) {
			t.Errorf("%s was adopted: %v", name, err)
		}
	}
	if _, err := h.signOn("the-admins-own-subject"); err == nil {
		t.Error("the subject signs in")
	}
}
